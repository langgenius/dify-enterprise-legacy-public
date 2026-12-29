package dispenser

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/wire"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/audit-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	httpUtils "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
	"github.com/langgenius/dify-enterprise/pkg/util/ptr"
	ants "github.com/panjf2000/ants/v2"
)

const (
	defaultDispenserPoolSize = 16
	defaultHandlerTimeout    = 10 * time.Minute
)

type APIRouter interface {
	Match(entry *biz.LogEntry, logger *slog.Logger) (biz.AuditHandler, error)
	Register(method httpUtils.HTTPMethod, pattern string, handler biz.AuditHandler)
}

type dispenser struct {
	router APIRouter
	logger *slog.Logger
	pool   *ants.Pool

	auditRepo      biz.AuditLogRepo
	lookupRepo     biz.AuditResourceLookupRepo
	difyRepo       biz.DifyRepo
	enterpriseRepo biz.EnterpriseRepo

	handlerTimeout time.Duration
}

func NewDispenser(enterpriseRepo biz.EnterpriseRepo, difyRepo biz.DifyRepo, logger *slog.Logger, auditRepo biz.AuditLogRepo, lookupRepo biz.AuditResourceLookupRepo, serverConf *conf.Server) (biz.Dispenser, func(), error) {
	var poolSize int
	if v := int(serverConf.Audit.DispenserPoolSize); v > 0 {
		poolSize = v
	} else {
		poolSize = defaultDispenserPoolSize
		logger.Warn("dispenser pool size is not set, using default value", "poolSize", poolSize)
	}
	pool, err := ants.NewPool(poolSize, ants.WithPreAlloc(true))
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create audit dispenser pool: %v", err)
	}

	var handlerTimeout time.Duration
	if v := serverConf.Audit.DispenserHandlerTimeout.AsDuration(); v > 0 {
		handlerTimeout = v
	} else {
		handlerTimeout = defaultHandlerTimeout
		logger.Warn("dispenser handler timeout is not set, using default value", "timeout", handlerTimeout)
	}

	ret := &dispenser{
		router:         apiRouter,
		logger:         logger,
		auditRepo:      auditRepo,
		lookupRepo:     lookupRepo,
		difyRepo:       difyRepo,
		enterpriseRepo: enterpriseRepo,
		pool:           pool,
		handlerTimeout: handlerTimeout,
	}

	cleanup := func() {
		pool.Tune(0)
		pool.Release()
	}

	return ret, cleanup, nil
}

func (d *dispenser) GetHandler(entry *biz.LogEntry) (biz.AuditHandler, error) {
	handler, err := d.router.Match(entry, d.logger)
	if err != nil {
		return nil, err
	}
	return handler, nil
}

func (d *dispenser) Handle(entry *biz.LogEntry) {
	if d.pool == nil {
		d.processEntry(entry)
		return
	}
	if err := d.pool.Submit(func() {
		d.processEntry(entry)
	}); err != nil {
		d.logger.Error("failed to submit audit log entry to pool", "error", err)
		d.processEntry(entry)
	}
}

func (d *dispenser) processEntry(entry *biz.LogEntry) {
	handler, err := d.GetHandler(entry)
	if err != nil {
		d.logger.Debug("failed to get handler", "entry", entry.SimpleString())
		return
	}

	d.logger.Info("handling entry", "entry", entry.SimpleString())

	ctx, cancel := context.WithTimeout(context.Background(), d.handlerTimeout)
	defer func() {
		if r := recover(); r != nil {
			d.logger.Error("panic occurred while handling entry", "entry", entry, "panic", r)
		}
		cancel()
	}()

	d.fillUserInfo(ctx, entry, d.difyRepo, d.lookupRepo)
	d.fillSysUserInfo(ctx, entry, d.enterpriseRepo, d.lookupRepo)

	deps := &biz.AuditHandlerToolBox{
		DifyRepo:       d.difyRepo,
		AuditLogRepo:   d.auditRepo,
		LookupRepo:     d.lookupRepo,
		EnterpriseRepo: d.enterpriseRepo,
		Logger:         d.logger,
	}
	handler(entry, deps, ctx)
}

// fillUserInfo resolves member information. fillSysUserInfo is invoked afterwards
// only if UserName is still empty, so whichever succeeds first wins.
func (d *dispenser) fillUserInfo(ctx context.Context, entry *biz.LogEntry, difyRepo biz.DifyRepo, lookupRepo biz.AuditResourceLookupRepo) {
	if entry.UserID == "" || entry.UserName != "" {
		return
	}

	var UserName string
	if lookup, err := lookupRepo.Get(ctx, &biz.AuditResourceLookupSelector{
		SubjectID: &entry.UserID,
		Scope:     ptr.StringPtr(biz.ResourceScopeMember.String()),
	}); err == nil {
		UserName = lookup.SubjectName
	} else {
		account, err := difyRepo.GetAccountByID(ctx, entry.UserID)
		if err != nil {
			return
		}
		UserName = account.Name
		if _, err := lookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   entry.UserID,
			Scope:       biz.ResourceScopeMember.String(),
			SubjectName: UserName,
		}); err != nil {
			return
		}
	}

	entry.UserName = UserName
}

// fillSysUserInfo is the fallback for system accounts when member info was not found.
func (d *dispenser) fillSysUserInfo(ctx context.Context, entry *biz.LogEntry, enterpriseRepo biz.EnterpriseRepo, lookupRepo biz.AuditResourceLookupRepo) {
	if entry.UserID == "" || entry.UserName != "" {
		return
	}

	var UserName string
	if lookup, err := lookupRepo.Get(ctx, &biz.AuditResourceLookupSelector{
		SubjectID: &entry.UserID,
		Scope:     ptr.StringPtr(biz.ResourceScopeSystemUser.String()),
	}); err == nil {
		UserName = lookup.SubjectName
	} else {
		account, err := enterpriseRepo.GetSysUserByID(ctx, entry.UserID)
		if err != nil {
			return
		}
		UserName = account.Name
		if _, err := lookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   entry.UserID,
			Scope:       biz.ResourceScopeSystemUser.String(),
			SubjectName: UserName,
		}); err != nil {
			return
		}
	}

	entry.UserName = UserName
}

// attributeToCreator records API key requests, which carry no user ID, under the resource creator.
func attributeToCreator(entry *biz.LogEntry, creatorID string) {
	if entry.UserID != "" {
		return
	}
	entry.UserID = creatorID
	entry.UserName = GetSecretKey(entry)
}

var ProviderSet = wire.NewSet(
	NewDispenser,
)
