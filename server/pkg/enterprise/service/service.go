package service

import (
	"github.com/google/wire"
)

// ProviderSet is service providers.
var ProviderSet = wire.NewSet(
	NewTelemetryService,
	NewHumanInputService,
	NewUserService,
	NewWorkspaceService,
	NewMemberService,
	NewSSOService,
	NewLicenseService,
	NewConsoleSSOService,
	NewWebSSOService,
	NewSecretKeyService,
	NewBrandingService,
	NewAdminMemberService,
	NewAdminWorkspaceService,
	NewAdminWorkspaceMemberService,
	NewAdminModelCredentialService,
	NewAdminGroupService,
	NewAdminGroupMemberService,
	NewAdminAppService,
	NewMFAService,
	NewWebAppService,
	NewSCIMService,
	NewPluginService,
	NewDashboardSSOLoginService,
	NewEnterpriseSystemService,
	NewCookieUsecase,
	NewPasswordPolicyService,
	NewOtelExporterService,
	NewDeviceFlowDispatcher,
	NewDeviceFlowInitiateService,
	NewAuthInnerService,
	NewResourceGroupInnerService,
	NewResourceGroupService,
	NewMCPTokenService,
)
