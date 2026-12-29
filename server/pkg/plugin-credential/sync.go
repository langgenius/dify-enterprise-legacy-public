package plugincredential

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

// CredentialRegistry is an interface for credential registry operations
type CredentialRegistry interface {
	SetCredential(ctx context.Context, credentialID string) error
	DeleteCredential(ctx context.Context, credentialID string) error
	BatchSetCredentials(ctx context.Context, credentialIDs []string) error
	ClearAllCredentials(ctx context.Context) error
}

// CredentialSyncHelper provides credential registry synchronization operations
type CredentialSyncHelper struct {
	registry CredentialRegistry
	redis    *redisutil.DifyRedis
	logger   *slog.Logger
}

// NewCredentialSyncHelper creates a new CredentialSyncHelper
func NewCredentialSyncHelper(
	registry CredentialRegistry,
	redis *redisutil.DifyRedis,
	logger *slog.Logger,
) *CredentialSyncHelper {
	return &CredentialSyncHelper{
		registry: registry,
		redis:    redis,
		logger:   logger,
	}
}

// Sync syncs a credential ID to the registry
func (h *CredentialSyncHelper) Sync(ctx context.Context, difyCredentialID string) error {
	return h.registry.SetCredential(ctx, difyCredentialID)
}

// BatchSync syncs multiple credential IDs to the registry
func (h *CredentialSyncHelper) BatchSync(ctx context.Context, difyCredentialIDs []string) error {
	return h.registry.BatchSetCredentials(ctx, difyCredentialIDs)
}

// Delete removes a credential from the registry
func (h *CredentialSyncHelper) Delete(ctx context.Context, difyCredentialID string) error {
	return h.registry.DeleteCredential(ctx, difyCredentialID)
}

// ClearAll clears all credentials from the registry
func (h *CredentialSyncHelper) ClearAll(ctx context.Context) error {
	return h.registry.ClearAllCredentials(ctx)
}

// SyncAndRevoke syncs a credential to the registry and revokes the tenant cache
func (h *CredentialSyncHelper) SyncAndRevoke(ctx context.Context, credentialID, tenantID string) error {
	if err := h.registry.SetCredential(ctx, credentialID); err != nil {
		return fmt.Errorf("sync credential %s: %w", credentialID, err)
	}
	return h.RevokeCache(ctx, tenantID)
}

// DeleteAndRevoke removes a credential from the registry and revokes the tenant cache
func (h *CredentialSyncHelper) DeleteAndRevoke(ctx context.Context, credentialID, tenantID string) error {
	if err := h.registry.DeleteCredential(ctx, credentialID); err != nil {
		return fmt.Errorf("delete credential %s: %w", credentialID, err)
	}
	return h.RevokeCache(ctx, tenantID)
}

// BatchSyncAndRevoke syncs multiple credentials to the registry and revokes caches for affected tenants
func (h *CredentialSyncHelper) BatchSyncAndRevoke(ctx context.Context, credentialIDs, tenantIDs []string) error {
	if err := h.registry.BatchSetCredentials(ctx, credentialIDs); err != nil {
		return fmt.Errorf("batch sync %d credentials: %w", len(credentialIDs), err)
	}
	return h.revokeCaches(ctx, tenantIDs)
}

// revokeCaches revokes caches for multiple tenants (deduplicates tenant IDs)
func (h *CredentialSyncHelper) revokeCaches(ctx context.Context, tenantIDs []string) error {
	seen := make(map[string]struct{}, len(tenantIDs))
	for _, tenantID := range tenantIDs {
		if _, ok := seen[tenantID]; ok {
			continue
		}
		seen[tenantID] = struct{}{}
		if err := h.RevokeCache(ctx, tenantID); err != nil {
			return err
		}
	}
	return nil
}

// RevokeToolCache matches the legacy and fingerprinted ToolProviderCredentialsCache entries.
// Delete the keys separately because they can occupy different Redis Cluster slots.
func (h *CredentialSyncHelper) RevokeToolCache(ctx context.Context, tenantID, provider, credentialID string) error {
	key := fmt.Sprintf("tool_credentials:tenant_id:%s:provider:%s:credential_id:%s", tenantID, provider, credentialID)
	if err := h.redis.DelKeys(ctx, key); err != nil {
		return err
	}
	return h.redis.DelKeys(ctx, key+":snapshot")
}

// RevokeCache invalidates a workspace's v2 model caches or sweeps legacy model keys before global deletion.
func (h *CredentialSyncHelper) RevokeCache(ctx context.Context, tenantID string) error {
	h.logger.InfoContext(ctx, "revoking credential cache for tenant", "tenant_id", tenantID)
	suffix := "_credentials:tenant_id:*:id:*"
	if tenantID != "*" {
		// Dify can refill decrypted credentials from cached model and load balancing snapshots.
		if err := h.invalidateProviderConfigurations(ctx, tenantID); err != nil {
			return err
		}
		suffix = "_credentials:v2:tenant_id:" + redisutil.EscapeGlobLiteral(tenantID) + ":id:*"
	}
	for _, prefix := range []string{"provider", "provider_model", "load_balancing_provider_model"} {
		pattern := prefix + suffix
		if err := h.redis.DeleteKeysByPattern(ctx, pattern); err != nil {
			return fmt.Errorf("revoke credential cache %s: %w", pattern, err)
		}
	}
	return nil
}

func (h *CredentialSyncHelper) invalidateProviderConfigurations(ctx context.Context, tenantID string) error {
	// Match _ProviderConfigurationSourceCache.invalidate_tenant in Dify's provider_manager.py.
	const versionTTL = 360 * time.Second
	sources := []string{
		"provider_credentials",
		"provider_models",
		"provider_model_credentials",
		"provider_load_balancing_configs",
	}
	pipe := h.redis.Client().Pipeline()
	for _, source := range sources {
		key := fmt.Sprintf("provider_configurations:tenant:%s:source:%s:version", tenantID, source)
		pipe.Incr(ctx, key)
		pipe.Expire(ctx, key, versionTTL)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("invalidate provider configurations for tenant %s: %w", tenantID, err)
	}
	return nil
}
