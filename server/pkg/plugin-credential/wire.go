package plugincredential

import (
	"github.com/google/wire"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/allocation"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/credential"
	credentialpolicy "github.com/langgenius/dify-enterprise/pkg/plugin-credential/credential_policy"
	appmodelconfig "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/app_model_config"
	customermodel "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/customer_model"
	loadbalancing "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/load_balancing"
	modelcredential "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/model_credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/provider"
	providermodel "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/provider_model"
	toolprovider "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/tool_provider"
)

var ProviderSet = wire.NewSet(
	credential.NewRepo,
	allocation.NewRepo,
	credentialpolicy.NewRepo,
	toolprovider.NewRepo,
	modelcredential.NewRepo,
	customermodel.NewRepo,
	providermodel.NewRepo,
	loadbalancing.NewRepo,
	appmodelconfig.NewRepo,
	provider.NewRepo,
)

var HelperProviderSet = wire.NewSet(
	NewDeclarationHelper,
	NewCredentialSyncHelper,
)

var CommonProviderSet = wire.NewSet(
	ProviderSet,
	credential.NewCommonUsecase,
	allocation.NewCommonUsecase,
	credentialpolicy.NewCommonUsecase,
	toolprovider.NewCommonUsecase,
	modelcredential.NewCommonUsecase,
	customermodel.NewCommonUsecase,
	providermodel.NewCommonUsecase,
	appmodelconfig.NewCommonUsecase,
	loadbalancing.NewCommonUsecase,
)
