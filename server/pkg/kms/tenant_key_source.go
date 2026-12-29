package kms

import (
	"context"
	"log/slog"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

const (
	GlobalTenantKeyPairLockKey = "ENTERPRISE_GLOBAL_TENANT_KEY_PAIR_CREATE_LOCK"

	GlobalTenantKeyPairCacheKey = "ENTERPRISE_GLOBAL_TENANT_KEY_PAIR_CACHE"
	GlobalTenantKeyPairCacheTTL = 24 * time.Hour
)

// GlobalTenantKeySource implements RSAKeySource using a global RSA key pair
// stored in sysconf. The key pair is auto-provisioned on first use and cached
// in Redis for performance.
type GlobalTenantKeySource struct {
	sysConfigRepo sysconf.SysConfigRepo
	cache         *redisutil.Cache
	redis         *redisutil.DifyRedis
	logger        *slog.Logger
}

func NewGlobalTenantKeySource(sysConfigRepo sysconf.SysConfigRepo, redis *redisutil.DifyRedis, logger *slog.Logger) (*GlobalTenantKeySource, error) {
	ret := &GlobalTenantKeySource{
		sysConfigRepo: sysConfigRepo,
		redis:         redis,
		cache:         redis.NewCache(),
		logger:        logger,
	}
	err := ret.initGlobalTenantKeyPair()
	if err != nil {
		return nil, err
	}

	return ret, nil
}

func (p *GlobalTenantKeySource) initGlobalTenantKeyPair() error {
	ttl := 30 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), ttl)
	defer cancel()

	lock := p.redis.NewDistributedLock(GlobalTenantKeyPairLockKey, ttl)
	if err := lock.Lock(ctx); err != nil {
		if redisutil.ErrorLockAlreadyExists.Is(err) {
			p.logger.Info("Another process is already initializing the global tenant key pair, skipping...")
			return nil
		}
		return err
	}
	defer lock.Unlock(ctx)

	var settings *sysconf.GlobalTenantKeyPair
	var err error
	settings, err = sysconf.Get(ctx, p.sysConfigRepo, sysconf.GLOBAL_TENANT_KEY_PAIR)
	if err != nil {
		if data.IsNotFound(err) {
			// generate new key pair
			p.logger.Info("generating new global tenant key pair...")
			privateKey, publicKeyPEM, err := GenerateKeyPair()
			if err != nil {
				return err
			}
			settings = &sysconf.GlobalTenantKeyPair{
				PublicKey:  publicKeyPEM,
				PrivateKey: ExportPrivateKeyPEM(privateKey),
			}
			err = sysconf.Set(ctx, p.sysConfigRepo, sysconf.GLOBAL_TENANT_KEY_PAIR, settings)
			if err != nil {
				return err
			}
		} else {
			return err
		}
	}

	p.logger.Debug("loaded global tenant key pair from system settings", "key_pair", settings)

	// set cache
	if err = p.cache.SetJSON(ctx, GlobalTenantKeyPairCacheKey, settings, GlobalTenantKeyPairCacheTTL); err != nil {
		return err
	}

	return nil
}

func (p *GlobalTenantKeySource) getGlobalTenantKeyPair(ctx context.Context) (*sysconf.GlobalTenantKeyPair, error) {
	// first check cache
	var keyPair *sysconf.GlobalTenantKeyPair = &sysconf.GlobalTenantKeyPair{}
	if err := p.cache.GetJSON(ctx, GlobalTenantKeyPairCacheKey, keyPair); err != nil {
		// not found in cache, get from system settings
		keyPair, err = sysconf.Get(ctx, p.sysConfigRepo, sysconf.GLOBAL_TENANT_KEY_PAIR)
		if err != nil {
			return nil, err
		}
		// set cache
		if err := p.cache.SetJSON(ctx, GlobalTenantKeyPairCacheKey, keyPair, GlobalTenantKeyPairCacheTTL); err != nil {
			return nil, err
		}
	} else {
		// refresh cache
		if err := p.cache.ExtendTTL(ctx, GlobalTenantKeyPairCacheKey, GlobalTenantKeyPairCacheTTL); err != nil {
			return nil, err
		}
	}

	p.logger.Debug("get global tenant key pair from cache", "key_pair", keyPair)
	return keyPair, nil
}

func (p *GlobalTenantKeySource) GetTenantPublicKey(ctx context.Context, tenantID string) (string, error) {
	keyPair, err := p.getGlobalTenantKeyPair(ctx)
	if err != nil {
		return "", err
	}
	return keyPair.PublicKey, nil
}

func (p *GlobalTenantKeySource) GetTenantPrivateKey(ctx context.Context, tenantID string) (string, error) {
	keyPair, err := p.getGlobalTenantKeyPair(ctx)
	if err != nil {
		return "", err
	}
	return keyPair.PrivateKey, nil
}

// WorkspaceTenantKeySource implements RSAKeySource by reading per-workspace
// public keys. Private key is not available (encrypt-only).
type WorkspaceTenantKeySource struct {
	workspaceUsecase *workspace.WorkspaceCommonUsecase
}

func NewWorkspaceTenantKeySource(workspaceUsecase *workspace.WorkspaceCommonUsecase) *WorkspaceTenantKeySource {
	return &WorkspaceTenantKeySource{
		workspaceUsecase: workspaceUsecase,
	}
}

func (p *WorkspaceTenantKeySource) GetTenantPublicKey(ctx context.Context, tenantID string) (string, error) {
	ws, err := p.workspaceUsecase.Get(ctx, tenantID)
	if err != nil {
		return "", err
	}
	return ws.EncryptPublicKey, nil
}

func (p *WorkspaceTenantKeySource) GetTenantPrivateKey(ctx context.Context, tenantID string) (string, error) {
	return "", nil
}
