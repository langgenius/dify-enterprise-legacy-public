package plugincredential

import (
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/allocation"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/credential"
	credentialpolicy "github.com/langgenius/dify-enterprise/pkg/plugin-credential/credential_policy"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
	appmodelconfig "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/app_model_config"
	customermodel "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/customer_model"
	loadbalancing "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/load_balancing"
	modelcredential "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/model_credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/provider"
	providermodel "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/provider_model"
	toolprovider "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/tool_provider"
)

type Credential = credential.Credential
type CredentialSelector = credential.Selector
type ListOption = credential.ListOption
type Pagination = credential.Pagination
type ListCredentialGroupByPluginItem = credential.ListCredentialGroupByPluginItem
type ListAllWithGroupByPluginResult = credential.ListAllWithGroupByPluginResult
type CredentialRepo = credential.Repo
type CredentialCommonUsecase = credential.CommonUsecase

type CredentialTenantJoin = allocation.TenantJoin
type CredentialTenantJoinSelector = allocation.Selector
type CredentialTenantJoinListOption = allocation.ListOption
type CredentialTenantJoinRepo = allocation.Repo
type CredentialTenantJoinCommonUsecase = allocation.CommonUsecase

type CredentialPolicy = credentialpolicy.Policy
type CredentialPolicyRepo = credentialpolicy.Repo
type CredentialPolicyCommonUsecase = credentialpolicy.CommonUsecase

type BuiltinToolProvider = dify.BuiltinToolProvider
type BuiltinToolProviderSelector = dify.BuiltinToolProviderSelector
type BuiltinToolProviderFields = dify.BuiltinToolProviderFields
type BuiltinToolProviderRepo = toolprovider.Repo
type BuiltinToolProviderCommonUsecase = toolprovider.CommonUsecase

type DifyProviderCredential = dify.ProviderCredential
type DifyProviderCredentialSelector = dify.ProviderCredentialSelector
type DifyProviderCredentialFields = dify.ProviderCredentialFields
type DifyProviderCredentialRepo = modelcredential.Repo
type DifyProviderCredentialCommonUsecase = modelcredential.CommonUsecase

type ProviderModelCredential = dify.ProviderModelCredential
type ProviderModelCredentialSelector = dify.ProviderModelCredentialSelector
type ProviderModelCredentialFields = dify.ProviderModelCredentialFields
type ProviderModelCredentialRepo = customermodel.Repo
type ProviderModelCredentialCommonUsecase = customermodel.CommonUsecase

type ProviderModel = dify.ProviderModel
type ProviderModelSelector = dify.ProviderModelSelector
type ProviderModelFields = dify.ProviderModelFields
type ProviderModelRepo = providermodel.Repo
type ProviderModelCommonUsecase = providermodel.CommonUsecase

type LoadBalancingModelConfigCommonUsecase = loadbalancing.CommonUsecase
type CredentialSourceType = dify.CredentialSourceType

const (
	CredentialSourceTypeProvider    = dify.CredentialSourceTypeProvider
	CredentialSourceTypeCustomModel = dify.CredentialSourceTypeCustomModel
)

type ModelType = dify.ModelType

const (
	ModelTypeLLM           = dify.ModelTypeLLM
	ModelTypeTextEmbedding = dify.ModelTypeTextEmbedding
	ModelTypeRerank        = dify.ModelTypeRerank
	ModelTypeSpeech2Text   = dify.ModelTypeSpeech2Text
	ModelTypeTTS           = dify.ModelTypeTTS
	ModelTypeModeration    = dify.ModelTypeModeration
)

type DifyAppModelConfig = dify.AppModelConfig
type DifyAppModelConfigSelector = dify.AppModelConfigSelector
type DifyAppModelConfigRepo = appmodelconfig.Repo
type DifyAppModelConfigCommonUsecase = appmodelconfig.CommonUsecase

type DifyProvider = dify.Provider
type DifyProviderSelector = dify.ProviderSelector
type DifyProviderFields = dify.ProviderFields
type DifyProviderRepo = provider.Repo

var MapToJSON = dify.MapToJSON

var IsValidModelType = dify.IsValidModelType

var NormalizeModelType = dify.NormalizeModelType

// Use NewListOption to create a new ListOption whenever possible
func NewListOption(pageOption pagination.PageOption, selector *CredentialSelector) ListOption {
	return ListOption{
		PageOption: pagination.NormalizePageOption(pageOption, 10),
		Selector:   selector,
	}
}
