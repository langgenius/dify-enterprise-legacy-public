package kms

import (
	"fmt"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

// ProvideKeyProviderConfig extracts the KeyProviderConfig from service Data config.
// Wire uses this to supply *common.KeyProviderConfig to NewProviders.
func ProvideKeyProviderConfig(data *conf.Data) *common.KeyProviderConfig {
	if data == nil {
		return nil
	}
	return data.KeyProvider
}

// Providers holds the KMS key providers used throughout the application.
// Wire injects this struct; consumers access .Global and .Workspace.
type Providers struct {
	// Global is the enterprise-managed key provider with full encrypt+decrypt.
	// Used for managing credentials stored in the enterprise database.
	Global KeyProvider

	// Workspace is the per-workspace encrypt-only key provider.
	// Used to re-encrypt credentials when syncing to workspace Dify DB.
	Workspace KeyProvider
}

// NewProviders creates the KMS key providers based on configuration.
//
// The global provider is selected by cfg.Provider:
//   - "" or "local": local RSA key pair (default)
//   - "azure-keyvault": Azure Key Vault envelope encryption
//
// The workspace provider mirrors the global provider's backend so that
// credentials re-encrypted during sync can be decrypted by the community
// instance:
//   - local: RSA using the per-workspace public key PEM (encrypt_public_key).
//   - azure-keyvault: envelope encryption using the per-tenant KV key whose
//     reference the community stored in encrypt_public_key (dify-tenant-<id>).
func NewProviders(
	cfg *common.KeyProviderConfig,
	sysConfigRepo sysconf.SysConfigRepo,
	redis *redisutil.DifyRedis,
	workspaceUsecase *workspace.WorkspaceCommonUsecase,
	logger *slog.Logger,
) (*Providers, error) {
	global, err := newGlobalKeyProvider(cfg, sysConfigRepo, redis, logger)
	if err != nil {
		return nil, err
	}

	ws, err := newWorkspaceKeyProvider(cfg, workspaceUsecase, logger)
	if err != nil {
		return nil, err
	}

	return &Providers{
		Global:    global,
		Workspace: ws,
	}, nil
}

// newWorkspaceKeyProvider builds the per-workspace (tenant re-encryption) key
// provider. It selects the same backend type as the global provider but always
// resolves keys per tenant from the workspace's encrypt_public_key, and never
// provisions keys (they are owned by the community instance).
func newWorkspaceKeyProvider(
	cfg *common.KeyProviderConfig,
	workspaceUsecase *workspace.WorkspaceCommonUsecase,
	logger *slog.Logger,
) (KeyProvider, error) {
	providerType := KeyProviderTypeLocal
	if cfg != nil && cfg.Provider != "" {
		providerType = KeyProviderType(cfg.Provider)
	}

	switch providerType {
	case KeyProviderTypeLocal:
		// RSA reads the tenant's public key material (PEM) from encrypt_public_key.
		workspaceSource := NewWorkspaceTenantKeySource(workspaceUsecase)
		return NewRSAKeyProvider(workspaceSource, logger), nil

	case KeyProviderTypeAzureKeyVault:
		// Azure derives the per-tenant key name itself; no DB lookup needed.
		if cfg == nil || cfg.AzureKeyVault == nil {
			return nil, fmt.Errorf("azure key vault config is required when provider=%s", KeyProviderTypeAzureKeyVault)
		}
		akvCfg := cfg.AzureKeyVault
		return NewAzureKeyVaultWorkspaceProvider(akvCfg.Url, akvCfg.KeySize, logger)

	default:
		return nil, fmt.Errorf("unknown key provider type: %q", providerType)
	}
}

func newGlobalKeyProvider(
	cfg *common.KeyProviderConfig,
	sysConfigRepo sysconf.SysConfigRepo,
	redis *redisutil.DifyRedis,
	logger *slog.Logger,
) (KeyProvider, error) {
	providerType := KeyProviderTypeLocal
	if cfg != nil && cfg.Provider != "" {
		providerType = KeyProviderType(cfg.Provider)
	}

	switch providerType {
	case KeyProviderTypeLocal:
		source, err := NewGlobalTenantKeySource(sysConfigRepo, redis, logger)
		if err != nil {
			return nil, err
		}
		return NewRSAKeyProvider(source, logger), nil

	case KeyProviderTypeAzureKeyVault:
		if cfg == nil || cfg.AzureKeyVault == nil {
			return nil, fmt.Errorf("azure key vault config is required when provider=%s", KeyProviderTypeAzureKeyVault)
		}
		akvCfg := cfg.AzureKeyVault
		logger.Info("initializing Azure Key Vault key provider",
			slog.String("vault_url", akvCfg.Url),
			slog.Int("key_size", int(akvCfg.KeySize)),
		)
		return NewAzureKeyVaultKeyProvider(akvCfg.Url, akvCfg.KeySize, logger)

	default:
		return nil, fmt.Errorf("unknown key provider type: %q", providerType)
	}
}
