package biz

import (
	"github.com/google/wire"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/credentialregistry"
	"github.com/langgenius/dify-enterprise/pkg/kms"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/policy"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

// NewEncryptionHelperFromBiz creates an EncryptionHelper using KMS key providers
func NewEncryptionHelperFromBiz(providers *kms.Providers) *pc.EncryptionHelper {
	return pc.NewEncryptionHelper(providers.Global, providers.Workspace)
}

// NewCredentialRegistry creates a CredentialRegistry for the plugin-credential package
func NewCredentialRegistry(redis *redisutil.DifyRedis) pc.CredentialRegistry {
	return credentialregistry.NewCredentialManager(redis)
}

// ProviderSet is biz providers.
var ProviderSet = wire.NewSet(
	NewCredentialUsecase,
	NewModelCredentialJobs,
	NewModelCredentialJobConfig,
	NewTelemetryUsecase,
	NewCredentialTenantJoinUsecase,
	NewCredentialPolicyUsecase,
	NewInstalledPluginUsecase,
	NewAllWorkspacePluginUsecase,
	NewProviderConfigCache,
	NewEncryptionHelperFromBiz,
	NewCredentialRegistry,
	NewSyncHelper,
	// KMS key providers
	kms.ProvideKeyProviderConfig,
	kms.NewProviders,
	// Policy managers
	policy.ProviderSet,
	NewWorkspaceCredentialSyncWorker,
)

func NewModelCredentialJobConfig(config *conf.Server) ModelCredentialJobConfig {
	return ModelCredentialJobConfig{IdempotencySecret: config.GetPluginManager().GetInnerApiSecretKey()}
}
