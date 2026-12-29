package sysconf

import (
	"time"
)

var (
	USER_SSO_SETTINGS                            ConfigKey[SSOSettings]                            = ssoSettingsKey("USER_SSO_SETTINGS")
	WEB_SSO_SETTINGS                             ConfigKey[SSOSettings]                            = ssoSettingsKey("WEB_SSO_SETTINGS")
	DASHBOARD_SSO_SETTINGS                       ConfigKey[SSOSettings]                            = ssoSettingsKey("DASHBOARD_SSO_SETTINGS")
	SYSTEM_USER_SETTING                          ConfigKey[SystemUserSetting]                      = systemUserSettingKey("SYSTEM_USER_SETTING")
	PLUGIN_INSTALLATION_SETTINGS                 ConfigKey[PluginInstallationSettings]             = pluginInstallationSettingsKey("Plugin_Installation_Settings")
	PASSWORD_POLICY                              ConfigKey[string]                                 = passwordPolicyKey("PASSWORD_POLICY")
	GLOBAL_TENANT_KEY_PAIR                       ConfigKey[GlobalTenantKeyPair]                    = globalTenantKeyPairKey("ENTERPRISE_GLOBAL_TENANT_KEY_PAIR")
	LOGIN_TYPES_SETTINGS                         ConfigKey[LoginTypes]                             = loginTypesKey("LOGIN_TYPES_SETTINGS")
	BRANDING_INFO                                ConfigKey[BrandingInfo]                           = brandingInfoKey("BRANDING_INFO")
	SCIM_BEARER_TOKEN                            ConfigKey[map[string]string]                      = scimBearerTokenKey("SCIM_BEARER_TOKEN")
	MFA_ENABLED                                  ConfigKey[bool]                                   = mfaEnabledKey("MFA_ENABLED")
	SCIM_SETTINGS                                ConfigKey[ScimSettings]                           = scimSettingsKey("SCIM_SETTINGS")
	SCIM_LAST_SYNC_AT                            ConfigKey[time.Time]                              = scimLastSyncAtKey("SCIM_LAST_SYNC_AT")
	SYSTEM_WEB_APP_EMAIL_CODE_LOGIN_SETTINGS     ConfigKey[SystemWebAppEmailCodeLoginSettings]     = systemWebAppEmailCodeLoginSettingsKey("WEB_EMAIL_CODE_LOGIN")
	SYSTEM_WEB_APP_EMAIL_PASSWORD_LOGIN_SETTINGS ConfigKey[SystemWebAppEmailPasswordLoginSettings] = systemWebAppEmailPasswordLoginSettingsKey("WEB_EMAIL_PASSWORD_LOGIN")
	OTEL_EXPORTER_ENDPOINT                       ConfigKey[OtelConfig]                             = otelExporterEndpointKey("OTEL_EXPORTER_ENDPOINT")
	DEFAULT_WORKSPACE_ID                         ConfigKey[string]                                 = defaultWorkspaceIDKey("DEFAULT_WORKSPACE_ID")
)

type ConfigKey[T any] interface {
	Key() string
	Default() T
}

type ssoSettingsKey string

func (k ssoSettingsKey) Key() string {
	return string(k)
}

func (k ssoSettingsKey) Default() SSOSettings {
	return SSOSettings{
		SessionTimeout: 7,
	}
}

type systemUserSettingKey string

func (k systemUserSettingKey) Key() string {
	return string(k)
}

func (k systemUserSettingKey) Default() SystemUserSetting {
	return SystemUserSetting{
		IsAllowRegister:          true,
		EnableEmailPasswordLogin: true,
	}
}

type pluginInstallationSettingsKey string

func (k pluginInstallationSettingsKey) Key() string {
	return string(k)
}

func (k pluginInstallationSettingsKey) Default() PluginInstallationSettings {
	return PluginInstallationSettings{
		RestrictToMarketplaceOnly: false,
		PluginInstallationScope:   0,
	}
}

type passwordPolicyKey string

func (k passwordPolicyKey) Key() string {
	return string(k)
}

func (k passwordPolicyKey) Default() string {
	return ""
}

type globalTenantKeyPairKey string

func (k globalTenantKeyPairKey) Key() string {
	return string(k)
}

func (k globalTenantKeyPairKey) Default() GlobalTenantKeyPair {
	return GlobalTenantKeyPair{}
}

type loginTypesKey string

func (k loginTypesKey) Key() string {
	return string(k)
}

func (k loginTypesKey) Default() LoginTypes {
	return LoginTypes{
		EnableEmailPasswordLogin: true,
	}
}

type brandingInfoKey string

func (k brandingInfoKey) Key() string {
	return string(k)
}

func (k brandingInfoKey) Default() BrandingInfo {
	return BrandingInfo{
		Enabled:          true,
		ApplicationTitle: "Dify",
		LoginPageLogo:    DIFY_LOGO_BASE64,
		WorkspaceLogo:    DIFY_LOGO_BASE64,
		Favicon:          DIFY_FAVICON_BASE64,
	}
}

type scimBearerTokenKey string

func (k scimBearerTokenKey) Key() string {
	return string(k)
}

func (k scimBearerTokenKey) Default() map[string]string {
	return map[string]string{}
}

type mfaEnabledKey string

func (k mfaEnabledKey) Key() string {
	return string(k)
}

func (k mfaEnabledKey) Default() bool {
	return false
}

type scimSettingsKey string

func (k scimSettingsKey) Key() string {
	return string(k)
}

func (k scimSettingsKey) Default() ScimSettings {
	return ScimSettings{}
}

type scimLastSyncAtKey string

func (k scimLastSyncAtKey) Key() string {
	return string(k)
}

func (k scimLastSyncAtKey) Default() time.Time {
	return time.Time{}
}

type systemWebAppEmailCodeLoginSettingsKey string

func (k systemWebAppEmailCodeLoginSettingsKey) Key() string {
	return string(k)
}

func (k systemWebAppEmailCodeLoginSettingsKey) Default() SystemWebAppEmailCodeLoginSettings {
	return SystemWebAppEmailCodeLoginSettings{
		Enabled: false,
	}
}

type systemWebAppEmailPasswordLoginSettingsKey string

func (k systemWebAppEmailPasswordLoginSettingsKey) Key() string {
	return string(k)
}

func (k systemWebAppEmailPasswordLoginSettingsKey) Default() SystemWebAppEmailPasswordLoginSettings {
	return SystemWebAppEmailPasswordLoginSettings{
		Enabled: false,
	}
}

type otelExporterEndpointKey string

func (k otelExporterEndpointKey) Key() string {
	return string(k)
}

func defaultOtelExporterEndpoint() OtelExporterEndpoint {
	return OtelExporterEndpoint{
		Compression: CompressionGzip,
		Protocol:    ExporterProtocolHttpProtobuf,
		Timeout:     10 * time.Second,
		Headers:     make(map[string]string),
		TLS: OtelExporterTlsConfig{
			CAPem:    "",
			Insecure: false,
		},
	}
}

func (k otelExporterEndpointKey) Default() OtelConfig {
	return OtelConfig{
		Mode:            EndpointModeUnified,
		MetricsEndpoint: defaultOtelExporterEndpoint(),
		TracesEndpoint:  defaultOtelExporterEndpoint(),
		LogsEndpoint:    defaultOtelExporterEndpoint(),
	}
}

type defaultWorkspaceIDKey string

func (k defaultWorkspaceIDKey) Key() string {
	return string(k)
}

func (k defaultWorkspaceIDKey) Default() string {
	return ""
}
