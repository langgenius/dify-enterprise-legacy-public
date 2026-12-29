package biz

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/types"
	"github.com/langgenius/dify-enterprise/pkg/lock"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

const (
	allWorkspacePluginLockKey = "enterprise:plugin_manager:all_workspace_plugin_lock"

	installLockTTL = 5 * time.Minute

	maxJoinedErrors = 10
)

var ErrInstallLockUnavailable = errors.New("plugin install lock unavailable")

type policyPluginInstaller interface {
	InstalledTenantsForPlugin(ctx context.Context, pluginID string) (map[string]plugin.InstalledPluginRef, error)
	InstallPluginToTenant(
		ctx context.Context, tenantID, pluginUniqueIdentifier string, source types.PluginSource,
	) (string, error)
	UpgradePluginForTenant(
		ctx context.Context, tenantID, originalPluginUniqueIdentifier, pluginUniqueIdentifier string,
		source types.PluginSource,
	) (string, error)
}

type policyWorkspaceLister interface {
	List(ctx context.Context, selector workspace.Selector) ([]*workspace.Workspace, error)
}

type policyCredentialSyncer interface {
	SyncAllForPlugin(ctx context.Context, pluginID string) error
}

type AllWorkspacePluginUsecase struct {
	policyRepo  plugin.AllWorkspacePolicyRepository
	installer   policyPluginInstaller
	workspaces  policyWorkspaceLister
	credentials policyCredentialSyncer
	installLock lock.DLock
	redis       *redisutil.DifyRedis
	serverConf  *conf.Server
	logger      *slog.Logger
}

func NewAllWorkspacePluginUsecase(
	policyRepo plugin.AllWorkspacePolicyRepository,
	installUsecase plugin.PluginInstallUsecase,
	workspaceUsecase *workspace.WorkspaceCommonUsecase,
	credentialUsecase *CredentialUsecase,
	installLock lock.DLock,
	redis *redisutil.DifyRedis,
	serverConf *conf.Server,
	logger *slog.Logger,
) *AllWorkspacePluginUsecase {
	return &AllWorkspacePluginUsecase{
		policyRepo:  policyRepo,
		installer:   installUsecase,
		workspaces:  workspaceUsecase,
		credentials: credentialUsecase,
		installLock: installLock,
		redis:       redis,
		serverConf:  serverConf,
		logger:      logger,
	}
}

func (uc *AllWorkspacePluginUsecase) ReconcileWorkspace(ctx context.Context, workspaceID string) error {
	policies, err := uc.policyRepo.List(ctx)
	if err != nil {
		return fmt.Errorf("workspace %s: list policies: %w", workspaceID, err)
	}
	if len(policies) == 0 {
		return nil
	}

	id, err := uuid.Parse(workspaceID)
	if err != nil {
		return fmt.Errorf("workspace %s: parse id: %w", workspaceID, err)
	}
	active, err := uc.workspaces.List(ctx, workspace.Selector{
		Status:       workspace.WorkspaceStatusNormal.String(),
		WorkspaceIDs: []uuid.UUID{id},
	})
	if err != nil {
		return fmt.Errorf("workspace %s: list workspace: %w", workspaceID, err)
	}
	if len(active) == 0 {
		return nil
	}

	return uc.applyPolicies(ctx, policies, []string{id.String()})
}

func refOrNil(ref plugin.InstalledPluginRef, ok bool) *plugin.InstalledPluginRef {
	if !ok {
		return nil
	}
	return &ref
}

func (uc *AllWorkspacePluginUsecase) applyTo(
	ctx context.Context, p *plugin.AllWorkspacePolicy, tenantID string, current *plugin.InstalledPluginRef,
) error {
	handle := uc.installLock.Lock(ctx, plugin.InstallLockKey(p.PluginUniqueIdentifier), installLockTTL)
	if !handle.IsLocked() {
		return fmt.Errorf("workspace %s: plugin %s: %w", tenantID, p.PluginID, ErrInstallLockUnavailable)
	}
	defer func() {
		if err := handle.Unlock(ctx); err != nil {
			uc.logger.Error("failed to release plugin install lock",
				"plugin_id", p.PluginID, "tenant_id", tenantID, "error", err)
		}
	}()

	if current == nil {
		if _, err := uc.installer.InstallPluginToTenant(
			ctx, tenantID, p.PluginUniqueIdentifier, types.PluginSource(p.Source),
		); err != nil {
			return fmt.Errorf("workspace %s: install plugin %s: %w", tenantID, p.PluginID, err)
		}
		return nil
	}

	if _, err := uc.installer.UpgradePluginForTenant(
		ctx, tenantID, current.PluginUniqueIdentifier, p.PluginUniqueIdentifier,
		types.PluginSource(current.Source),
	); err != nil {
		return fmt.Errorf("workspace %s: upgrade plugin %s: %w", tenantID, p.PluginID, err)
	}
	return nil
}

func (uc *AllWorkspacePluginUsecase) Reconcile(ctx context.Context) error {
	policies, err := uc.policyRepo.List(ctx)
	if err != nil {
		return fmt.Errorf("list policies: %w", err)
	}
	if len(policies) == 0 {
		return nil
	}
	return uc.reconcilePolicies(ctx, policies)
}

func (uc *AllWorkspacePluginUsecase) ReconcilePlugin(ctx context.Context, pluginID string) error {
	p, err := uc.policyRepo.Get(ctx, pluginID)
	if err != nil {
		return fmt.Errorf("plugin %s: get policy: %w", pluginID, err)
	}
	return uc.reconcilePolicies(ctx, []*plugin.AllWorkspacePolicy{p})
}

func (uc *AllWorkspacePluginUsecase) reconcilePolicies(
	ctx context.Context, policies []*plugin.AllWorkspacePolicy,
) error {
	workspaces, err := uc.workspaces.List(ctx, workspace.Selector{
		Status: workspace.WorkspaceStatusNormal.String(),
	})
	if err != nil {
		return fmt.Errorf("list workspaces: %w", err)
	}

	workspaceIDs := make([]string, 0, len(workspaces))
	for _, ws := range workspaces {
		workspaceIDs = append(workspaceIDs, ws.ID)
	}
	return uc.applyPolicies(ctx, policies, workspaceIDs)
}

func (uc *AllWorkspacePluginUsecase) applyPolicies(
	ctx context.Context, policies []*plugin.AllWorkspacePolicy, workspaceIDs []string,
) error {
	var errs []error
	for _, p := range policies {
		installed, err := uc.installer.InstalledTenantsForPlugin(ctx, p.PluginID)
		if err != nil {
			errs = append(errs, fmt.Errorf("plugin %s: resolve installations: %w", p.PluginID, err))
			continue
		}
		upgraded := false
		for _, workspaceID := range workspaceIDs {
			current, isInstalled := installed[workspaceID]
			if isInstalled && current.PluginUniqueIdentifier == p.PluginUniqueIdentifier {
				continue
			}
			if err := uc.applyTo(ctx, p, workspaceID, refOrNil(current, isInstalled)); err != nil {
				errs = append(errs, err)
				continue
			}
			upgraded = upgraded || isInstalled
		}
		if upgraded {
			if err := uc.credentials.SyncAllForPlugin(ctx, p.PluginID); err != nil {
				uc.logger.Error("failed to sync credentials after all-workspace plugin upgrade",
					"plugin_id", p.PluginID, "error", err)
			}
		}
	}
	return joinCapped(errs)
}

func joinCapped(errs []error) error {
	if len(errs) <= maxJoinedErrors {
		return errors.Join(errs...)
	}
	kept := make([]error, 0, maxJoinedErrors+1)
	kept = append(kept, errs[:maxJoinedErrors]...)
	kept = append(kept, fmt.Errorf("and %d further failures (%d in total)", len(errs)-maxJoinedErrors, len(errs)))
	return errors.Join(kept...)
}

func (uc *AllWorkspacePluginUsecase) Run(ctx context.Context) error {
	go uc.reconcileOnStartup(ctx, uc.serverConf.PluginManager.AllWorkspacePluginTimeout.AsDuration())
	return nil
}

func (uc *AllWorkspacePluginUsecase) reconcileOnStartup(ctx context.Context, ttl time.Duration) {
	sweepLock := uc.redis.NewDistributedLock(allWorkspacePluginLockKey, ttl)
	if err := sweepLock.Lock(ctx); err != nil {
		if redisutil.ErrorLockAlreadyExists.Is(err) {
			uc.logger.Info("skipping startup all-workspace plugin reconcile - sweep lock already held")
			return
		}
		uc.logger.Error("failed to acquire all-workspace plugin sweep lock", "error", err)
		return
	}
	defer func() {
		if err := sweepLock.Unlock(ctx); err != nil {
			uc.logger.Error("failed to release all-workspace plugin sweep lock", "error", err)
		}
	}()

	sweepCtx, cancel := context.WithTimeout(ctx, ttl)
	defer cancel()

	if err := uc.Reconcile(sweepCtx); err != nil {
		uc.logger.Error("initial all-workspace plugin reconcile failed", "error", err)
	}
}

func (uc *AllWorkspacePluginUsecase) Enable(ctx context.Context, p *plugin.AllWorkspacePolicy) error {
	if err := uc.policyRepo.Upsert(ctx, p); err != nil {
		return fmt.Errorf("plugin %s: upsert policy: %w", p.PluginID, err)
	}

	backfillCtx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx), uc.serverConf.PluginManager.AllWorkspacePluginTimeout.AsDuration(),
	)
	go func() {
		defer cancel()
		if err := uc.ReconcilePlugin(backfillCtx, p.PluginID); err != nil {
			uc.logger.Error("all-workspace plugin backfill failed", "plugin_id", p.PluginID, "error", err)
		}
	}()
	return nil
}

func (uc *AllWorkspacePluginUsecase) Disable(ctx context.Context, pluginID string) error {
	if err := uc.policyRepo.Delete(ctx, pluginID); err != nil {
		return fmt.Errorf("plugin %s: delete policy: %w", pluginID, err)
	}
	return nil
}
