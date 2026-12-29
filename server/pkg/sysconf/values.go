package sysconf

import (
	"time"
)

const (
	LicenseStatusInactive  LicenseStatus = "inactive"
	LicenseStatusActive    LicenseStatus = "active"
	LicenseStatusExpired   LicenseStatus = "expired"
	LicenseStatusExpiring  LicenseStatus = "expiring"
	LicenseStatusLost      LicenseStatus = "lost"
	LicenseStatusOverLimit LicenseStatus = "over_limit"

	// Dify Logo Base64
	DIFY_LOGO_BASE64 = "data:image/svg+xml;base64,PHN2ZyB3aWR0aD0iNDgiIGhlaWdodD0iMjIiIHZpZXdCb3g9IjAgMCA0OCAyMiIgZmlsbD0ibm9uZSIgeG1sbnM9Imh0dHA6Ly93d3cudzMub3JnLzIwMDAvc3ZnIj4KPGcgaWQ9IkRpZnkgTG9nbyI+CjxnIGlkPSJpZiI+CjxwYXRoIGQ9Ik0yMS4yMDAyIDQuMDY3MDZDMjIuNTYzMyA0LjA2NzA2IDIzLjA2NjYgMy4yMzE2OSAyMy4wNjY2IDIuMjAwNjRDMjMuMDY2NiAxLjE2OTYgMjIuNTYyMyAwLjMzNDIyOSAyMS4yMDAyIDAuMzM0MjI5QzE5LjgzOCAwLjMzNDIyOSAxOS4zMzM3IDEuMTY5NiAxOS4zMzM3IDIuMjAwNjRDMTkuMzMzNyAzLjIzMTY5IDE5LjgzOCA0LjA2NzA2IDIxLjIwMDIgNC4wNjcwNloiIGZpbGw9IiMwMDMzRkYiLz4KPHBhdGggZD0iTTI3LjczMzYgNC40NjY4N1Y1LjY2NzI1SDI0LjY2NjhWOC4zMzQyM0gyNy43MzM2VjE1LjAwMTJIMjIuNjY2OFY1LjY2ODE5SDE1Ljk5OThWOC4zMzUxN0gxOS43MzM2VjE1LjAwMjFIMTUuMzMzN1YxNy42NjkxSDM1LjMzMzdWMTUuMDAyMUgzMC42NjY4VjguMzM1MTdIMzUuMzMzN1Y1LjY2ODE5SDMwLjY2NjhWMy4wMDEyMUgzNS4zMzM3VjAuMzM0MjI5SDMxLjg2NzFDMjkuNTg3NyAwLjMzNDIyOSAyNy43MzM2IDIuMTg4NDEgMjcuNzMzNiA0LjQ2NzgxVjQuNDY2ODdaIiBmaWxsPSIjMDAzM0ZGIi8+CjwvZz4KPGcgaWQ9IkR5Ij4KPHBhdGggZD0iTTUuNjY2OTggMC4zMzM0NkgwVjE3LjY2NjVINS42NjY5OEMxMi42NjcgMTcuNjY2NSAxNC42NjcgMTMuNjY2NSAxNC42NjcgOC45OTk1QzE0LjY2NyA0LjMzMjUyIDEyLjY2NyAwLjMzMjUyIDUuNjY2OTggMC4zMzI1MlYwLjMzMzQ2Wk01LjczMzc3IDE1LjAwMDRIMy4yMDAzOFYzLjAwMDQ0SDUuNzMzNzdDOS43NTgyMyAzLjAwMDQ0IDExLjQ2NjYgNC45NzU5OCAxMS40NjY2IDkuMDAwNDRDMTEuNDY2NiAxMy4wMjQ5IDkuNzU4MjMgMTUuMDAwNCA1LjczMzc3IDE1LjAwMDRaIiBmaWxsPSJibGFjayIvPgo8cGF0aCBkPSJNNDQuODMzNSA1LjY2NzQyTDQyLjE2NjUgMTQuMzM0NEwzOS40OTk1IDUuNjY3NDJIMzYuMzMzTDQwLjIwMTMgMTYuODc5MUM0MC42MDQgMTguMDQ2NSAzOS45MjI5IDE5LjAwMDQgMzguNjg4NiAxOS4wMDA0SDM3LjMzM1YyMS42Njc0SDM5LjMyNTVDNDEuMDYzIDIxLjY2NzQgNDIuNjI2NSAyMC41Njg2IDQzLjIxNDUgMTguOTMzNkw0OCA1LjY2NzQySDQ0LjgzMzVaIiBmaWxsPSJibGFjayIvPgo8L2c+CjwvZz4KPC9zdmc+Cg=="
	// Dify Favicon Base64
	DIFY_FAVICON_BASE64 = "data:image/svg+xml;base64,PHN2ZyB3aWR0aD0iNjQiIGhlaWdodD0iNjQiIHZpZXdCb3g9IjAgMCA2NCA2NCIgZmlsbD0ibm9uZSIgeG1sbnM9Imh0dHA6Ly93d3cudzMub3JnLzIwMDAvc3ZnIj4KPGcgY2xpcC1wYXRoPSJ1cmwoI2NsaXAwXzE1NjJfNTYwOSkiPgo8Y2lyY2xlIGN4PSIzMiIgY3k9IjMyIiByPSIzMiIgZmlsbD0id2hpdGUiLz4KPGcgY2xpcC1wYXRoPSJ1cmwoI2NsaXAxXzE1NjJfNTYwOSkiPgo8cGF0aCBkPSJNMjMuMTQ1OCAyMi42MjkzQzI1LjczNTcgMjIuNjI5MyAyNi42OTIgMjEuMDQyMSAyNi42OTIgMTkuMDgzMUMyNi42OTIgMTcuMTI0MSAyNS43MzU3IDE1LjUzNTIgMjMuMTQ1OCAxNS41MzUyQzIwLjU1NTkgMTUuNTM1MiAxOS41OTk2IDE3LjEyMjQgMTkuNTk5NiAxOS4wODEzQzE5LjU5OTYgMjEuMDQwMyAyMC41NTc3IDIyLjYyNzUgMjMuMTQ1OCAyMi42Mjc1VjIyLjYyOTNaIiBmaWxsPSIjMDAzM0ZGIi8+CjxwYXRoIGQ9Ik0zNS41NTk2IDIzLjM4OVYyNS42Njk3SDI5LjczMjdWMzAuNzM2OUgzNS41NTk2VjQzLjQwNDJIMjUuOTMyN1YyNS42Njc5SDEzLjI2NzNWMzAuNzM1MkgyMC4zNjE0VjQzLjQwMjRIMTJWNDguNDY5N0g1MFY0My40MDI0SDQxLjEzMjdWMzAuNzM1Mkg1MFYyNS42Njc5SDQxLjEzMjdWMjAuNjAwNkg1MFYxNS41MzUySDQzLjQxMzVDMzkuMDgyNiAxNS41MzUyIDM1LjU1OTYgMTkuMDU4MSAzNS41NTk2IDIzLjM4OVoiIGZpbGw9IiMwMDMzRkYiLz4KPC9nPgo8L2c+CjxkZWZzPgo8Y2xpcFBhdGggaWQ9ImNsaXAwXzE1NjJfNTYwOSI+CjxyZWN0IHdpZHRoPSI2NCIgaGVpZ2h0PSI2NCIgZmlsbD0id2hpdGUiLz4KPC9jbGlwUGF0aD4KPGNsaXBQYXRoIGlkPSJjbGlwMV8xNTYyXzU2MDkiPgo8cmVjdCB3aWR0aD0iMzgiIGhlaWdodD0iMzIuOTMyNyIgZmlsbD0id2hpdGUiIHRyYW5zZm9ybT0idHJhbnNsYXRlKDEyIDE1LjUzNTIpIi8+CjwvY2xpcFBhdGg+CjwvZGVmcz4KPC9zdmc+Cg=="

	ExporterProtocolHttpProtobuf = "http/proto"
	ExporterProtocolHttpJson     = "http/json"
	ExporterProtocolGrpc         = "grpc"

	CompressionGzip = "gzip"
	CompressionNone = "none"
)

type SAMLConfig struct {
	IdPSSOUrl   string `json:"idp_sso_url"`
	Certificate string `json:"certificate"`
}

type OIDCConfig struct {
	IssuerUrl    string `json:"issuer_url"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	EnablePKCE   bool   `json:"enable_pkce"`
}

type OAuth2Config struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	AuthUrl      string `json:"auth_url"`
	TokenUrl     string `json:"token_url"`
	UserInfoUrl  string `json:"userinfo_url"`
	Scopes       string `json:"scopes"`
	EnablePKCE   bool   `json:"enable_pkce"`
}

type SSOIdPProvider struct {
	Protocol     string       `json:"protocol" binding:"oneof=saml oidc oauth2"`
	Provider     string       `json:"provider"`
	SAMLConfig   SAMLConfig   `json:"saml_config"`
	OIDCConfig   OIDCConfig   `json:"oidc_config"`
	OAuth2Config OAuth2Config `json:"oauth2_config"`
}

type SSOSettings struct {
	ID             string         `json:"id"`
	SSOEnforced    bool           `json:"sso_enforced"`
	SessionTimeout int            `json:"session_timeout"`
	SSOIdPProvider SSOIdPProvider `json:"sso_idp_provider"`
}

func (s *SSOSettings) GetSessionTimeout() time.Duration {
	return time.Hour * 24 * time.Duration(s.SessionTimeout)
}

type LicenseStatus string

type LicenseInfo struct {
	Status    LicenseStatus `json:"status"`
	ExpiredAt string        `json:"expired_at"`
}

type InfoConfig struct {
	SSOEnforcedForSignin         bool        `json:"sso_enforced_for_signin"`
	SSOEnforcedForSigninProtocol string      `json:"sso_enforced_for_signin_protocol"`
	SSOEnforcedForWeb            bool        `json:"sso_enforced_for_web"`
	SSOEnforcedForWebProtocol    string      `json:"sso_enforced_for_web_protocol"`
	EnableEmailCodeLogin         bool        `json:"enable_email_code_login"`
	EnableEmailPasswordLogin     bool        `json:"enable_email_password_login"`
	IsAllowRegister              bool        `json:"is_allow_register"`
	IsAllowCreateWorkspace       bool        `json:"is_allow_create_workspace"`
	License                      LicenseInfo `json:"license"`
}

type SystemUserSetting struct {
	IsAllowRegister          bool `json:"is_allow_register"`
	EnableEmailPasswordLogin bool `json:"enable_email_password_login"`
}

type PluginInstallationSettings struct {
	RestrictToMarketplaceOnly bool  `json:"restrict_to_marketplace_only"`
	PluginInstallationScope   int32 `json:"plugin_installation_scope"`
}

type GlobalTenantKeyPair struct {
	PublicKey  string `json:"public_key"`
	PrivateKey string `json:"private_key"`
}

type LoginTypes struct {
	EnableEmailCodeLogin     bool `json:"enable_email_code_login"`
	EnableEmailPasswordLogin bool `json:"enable_email_password_login"`
	IsAllowRegister          bool `json:"is_allow_register"`
	IsAllowCreateWorkspace   bool `json:"is_allow_create_workspace"`
}

// There's no json tag for this struct, for historical reasons
type BrandingInfo struct {
	Enabled          bool
	ApplicationTitle string
	LoginPageLogo    string
	WorkspaceLogo    string
	Favicon          string
}

type ScimSettings struct {
	Enabled bool `json:"enabled"`
}
type SystemWebAppEmailCodeLoginSettings struct {
	Enabled bool `json:"enabled"`
}

type SystemWebAppEmailPasswordLoginSettings struct {
	Enabled bool `json:"enabled"`
}

type OtelExporterTlsConfig struct {
	CAPem              string `json:"ca_pem"`
	Insecure           bool   `json:"insecure"`
	InsecureSkipVerify bool   `json:"insecure_skip_verify"`
	// optional
	ClientCertPem string `json:"cert_pem,omitempty"`
	ClientKeyPem  string `json:"key_pem,omitempty"`
}

type OtelExporterEndpoint struct {
	Enabled     bool                  `json:"enabled"`
	Endpoint    string                `json:"endpoint"`
	Compression string                `json:"compression"`
	Protocol    string                `json:"protocol"`
	Timeout     time.Duration         `json:"timeout"`
	Headers     map[string]string     `json:"headers"`
	TLS         OtelExporterTlsConfig `json:"tls"`
	HttpExtra   map[string]any        `json:"http_extra"`
	GrpcExtra   map[string]any        `json:"grpc_extra"`
}

type EndpointMode string

const (
	// Unified mode: metrics, traces, and logs are sent to the same endpoint
	EndpointModeUnified = "unified"
	// Dedicated mode: metrics, traces, and logs are sent to different endpoints
	EndpointModeDedicated = "dedicated"
)

type OtelConfig struct {
	Mode            EndpointMode         `json:"mode"`
	MetricsEndpoint OtelExporterEndpoint `json:"metrics_endpoint"`
	TracesEndpoint  OtelExporterEndpoint `json:"traces_endpoint"`
	LogsEndpoint    OtelExporterEndpoint `json:"logs_endpoint"`
}

func (o *OtelConfig) Equals(other *OtelConfig) bool {
	return o.Mode == other.Mode &&
		o.MetricsEndpoint.Equal(&other.MetricsEndpoint) &&
		o.TracesEndpoint.Equal(&other.TracesEndpoint) &&
		o.LogsEndpoint.Equal(&other.LogsEndpoint)
}

func (o *OtelExporterEndpoint) Equal(other *OtelExporterEndpoint) bool {
	return o.Endpoint == other.Endpoint &&
		o.Compression == other.Compression &&
		o.Protocol == other.Protocol &&
		o.Timeout == other.Timeout &&
		headersEqual(o.Headers, other.Headers) &&
		o.TLS.Equal(&other.TLS) &&
		o.Enabled == other.Enabled
}

func (o *OtelExporterTlsConfig) Equal(other *OtelExporterTlsConfig) bool {
	return o.CAPem == other.CAPem &&
		o.Insecure == other.Insecure &&
		o.ClientCertPem == other.ClientCertPem &&
		o.ClientKeyPem == other.ClientKeyPem &&
		o.InsecureSkipVerify == other.InsecureSkipVerify
}

func headersEqual(a, b map[string]string) bool {
	// Treat nil and empty maps as equal
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
