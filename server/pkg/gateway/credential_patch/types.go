package credentialpatch

// Tool Credential
type ToolCredentialEntry struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Provider       string         `json:"provider"`
	CredentialType string         `json:"credential_type"`
	IsDefault      bool           `json:"is_default"`
	Credentials    map[string]any `json:"credentials"`
}
type ToolCredentialEntryPatched struct {
	ToolCredentialEntry
	FromEnterprise  bool `json:"from_enterprise"`
	NotAllowedToUse bool `json:"not_allowed_to_use"`
}

type ListToolCredentialResponse struct {
	SupportedCredentialTypes   []string              `json:"supported_credential_types"`
	IsOAuthCustomClientEnabled bool                  `json:"is_oauth_custom_client_enabled"`
	Credentials                []ToolCredentialEntry `json:"credentials"`
}

type ListToolCredentialResponsePatched struct {
	SupportedCredentialTypes   []string                     `json:"supported_credential_types"`
	IsOAuthCustomClientEnabled bool                         `json:"is_oauth_custom_client_enabled"`
	Credentials                []ToolCredentialEntryPatched `json:"credentials"`
	AllowCustomToken           bool                         `json:"allow_custom_token"`
}

// Model Credential
type ProviderEntry struct {
	TenantID                 string              `json:"tenant_id"`
	Provider                 string              `json:"provider"`
	Label                    map[string]string   `json:"label"`
	Description              map[string]string   `json:"description"`
	IconSmall                map[string]string   `json:"icon_small"`
	IconLarge                map[string]string   `json:"icon_large"`
	Background               *string             `json:"background"`
	Help                     *map[string]any     `json:"help"`
	SupportedModelTypes      []string            `json:"supported_model_types"`
	ConfigurateMethods       []string            `json:"configurate_methods"`
	ProviderCredentialSchema *map[string]any     `json:"provider_credential_schema"`
	ModelCredentialSchema    *map[string]any     `json:"model_credential_schema"`
	PreferredProviderType    string              `json:"preferred_provider_type"`
	CustomConfiguration      CustomConfiguration `json:"custom_configuration"`
	SystemConfiguration      SystemConfiguration `json:"system_configuration"`
}

type CustomModel struct {
	Model                     string                `json:"model"`
	ModelType                 string                `json:"model_type"`
	Credentials               map[string]any        `json:"credentials"`
	CurrentCredentialID       string                `json:"current_credential_id"`
	AvailableModelCredentials []AvailableCredential `json:"available_model_credentials"`
}

type CustomModelPatched struct {
	CustomModel
	AvailableModelCredentials []AvailableCredentialPatched `json:"available_model_credentials"`
}

type CustomConfiguration struct {
	Status                string                `json:"status"`
	CurrentCredentialID   *string               `json:"current_credential_id"`
	CurrentCredentialName *string               `json:"current_credential_name"`
	AvailableCredentials  []AvailableCredential `json:"available_credentials"`
	CustomModels          []CustomModel         `json:"custom_models"`
	CanAddedModels        []CanAddedModel       `json:"can_added_models"`
}

type CanAddedModel struct {
	Model     string `json:"model"`
	ModelType string `json:"model_type"`
}

type AvailableCredential struct {
	CredentialID   string `json:"credential_id"`
	CredentialName string `json:"credential_name"`
}

type AvailableCredentialPatched struct {
	AvailableCredential
	FromEnterprise  bool `json:"from_enterprise"`
	NotAllowedToUse bool `json:"not_allowed_to_use"`
}

type SystemConfiguration struct {
	Enabled             bool                 `json:"enabled"`
	CurrentQuotaType    *string              `json:"current_quota_type"`
	QuotaConfigurations []QuotaConfiguration `json:"quota_configurations"`
}

type QuotaConfiguration struct {
	QuotaType      string          `json:"quota_type"`
	QuotaUnit      string          `json:"quota_unit"`
	QuotaLimit     int             `json:"quota_limit"`
	QuotaUsed      int             `json:"quota_used"`
	IsValid        bool            `json:"is_valid"`
	RestrictModels []RestrictModel `json:"restrict_models"`
}

type RestrictModel struct {
	Model         string  `json:"model"`
	BaseModelName *string `json:"base_model_name"`
	ModelType     string  `json:"model_type"`
}

type ListModelCredentialResponse struct {
	Data []ProviderEntry `json:"data"`
}

type ListModelCredentialResponsePatched struct {
	Data []ProviderEntryPatched `json:"data"`
}

type ProviderEntryPatched struct {
	ProviderEntry
	CustomConfiguration CustomConfigurationPatched `json:"custom_configuration"`
	AllowCustomToken    bool                       `json:"allow_custom_token"`
}

type CustomConfigurationPatched struct {
	CustomConfiguration
	AvailableCredentials []AvailableCredentialPatched `json:"available_credentials"`
	CustomModels         []CustomModelPatched         `json:"custom_models"`
}

func (entry *ProviderEntry) GetPatchedProviderEntry(customConfigPatch CustomConfigurationPatched) ProviderEntryPatched {
	return ProviderEntryPatched{
		ProviderEntry:       *entry,
		CustomConfiguration: customConfigPatch,
	}
}

// Load Balancing Credential
type ListProviderLoadBalancingCredentialResponse struct {
	Credentials           any                   `json:"credentials"`
	LoadBalancing         any                   `json:"load_balancing"`
	AvailableCredentials  []AvailableCredential `json:"available_credentials"`
	CurrentCredentialID   string                `json:"current_credential_id"`
	CurrentCredentialName string                `json:"current_credential_name"`
}
type ListProviderLoadBalancingCredentialResponsePatched struct {
	ListProviderLoadBalancingCredentialResponse
	AvailableCredentials []AvailableCredentialPatched `json:"available_credentials"`
	AllowCustomToken     bool                         `json:"allow_custom_token"`
}
