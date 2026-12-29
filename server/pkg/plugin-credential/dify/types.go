package dify

import (
	"encoding/json"
	"time"
)

// =============================================================================
// Tool Credentials (dify_builtin_tool_provider table)
// =============================================================================

// BuiltinToolProvider represents a tool provider credential in Dify database.
type BuiltinToolProvider struct {
	ID                   string
	Name                 string
	TenantID             string
	UserID               string
	Provider             string
	EncryptedCredentials string
	CreatedAt            time.Time
	UpdatedAt            time.Time
	IsDefault            bool
	CredentialType       string
	ExpiresAt            int64
}

// BuiltinToolProviderSelector provides filtering options for tool provider queries.
type BuiltinToolProviderSelector struct {
	ID                  *string
	IDIn                []string
	IDNotEQ             *string
	IDNotIn             []string
	Name                *string
	NameIn              []string
	NameContains        *string
	NameNotContains     *string
	TenantID            *string
	TenantIDIn          []string
	TenantIDNotIn       []string
	UserID              *string
	UserIDIn            []string
	UserIDNotIn         []string
	Provider            *string
	ProviderIn          []string
	ProviderNotIn       []string
	CredentialType      *string
	CredentialTypeIn    []string
	CredentialTypeNotIn []string
	IsDefault           *bool
	ExpiresAt           *int64
	ExpiresAtGt         *int64
	ExpiresAtLt         *int64
}

// BuiltinToolProviderFields provides fields for creating/updating tool providers.
type BuiltinToolProviderFields struct {
	ID                   string
	Name                 *string
	TenantID             *string
	UserID               *string
	Provider             *string
	EncryptedCredentials *string
	IsDefault            *bool
	CredentialType       *string
	ExpiresAt            *int64
}

// =============================================================================
// Model Credentials (dify_provider_credential table)
// =============================================================================

// ProviderCredential represents a model credential in Dify database.
type ProviderCredential struct {
	ID              string
	TenantID        string
	ProviderName    string
	CredentialName  string
	EncryptedConfig string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// ProviderCredentialSelector provides filtering options for model credential queries.
type ProviderCredentialSelector struct {
	ID                        *string
	IDIn                      []string
	IDNotEQ                   *string
	IDNotIn                   []string
	CredentialName            *string
	CredentialNameIn          []string
	CredentialNameContains    *string
	CredentialNameNotContains *string
	TenantID                  *string
	TenantIDIn                []string
	TenantIDNotIn             []string
	ProviderName              *string
	ProviderNameIn            []string
	ProviderNameNotIn         []string
	ProviderNameContains      *string
}

// ProviderCredentialFields provides fields for creating/updating model credentials.
type ProviderCredentialFields struct {
	ID              string
	CredentialName  *string
	TenantID        *string
	ProviderName    *string
	EncryptedConfig *string
}

// =============================================================================
// Customer Model Credentials (provider_model_credential table)
// =============================================================================

// ProviderModelCredential represents a customer model credential in Dify database.
type ProviderModelCredential struct {
	ID              string
	TenantID        string
	ProviderName    string
	ModelName       string
	ModelType       string
	CredentialName  string
	EncryptedConfig string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// ProviderModelCredentialSelector provides filtering options for customer model credential queries.
type ProviderModelCredentialSelector struct {
	ID                        *string
	IDIn                      []string
	IDNotEQ                   *string
	IDNotIn                   []string
	TenantID                  *string
	TenantIDIn                []string
	TenantIDNotIn             []string
	ProviderName              *string
	ProviderNameIn            []string
	ProviderNameNotIn         []string
	ProviderNameContains      *string
	ModelName                 *string
	ModelNameIn               []string
	ModelNameContains         *string
	ModelType                 *string
	ModelTypeIn               []string
	ModelTypeContains         *string
	CredentialName            *string
	CredentialNameIn          []string
	CredentialNameContains    *string
	CredentialNameNotContains *string
}

// ProviderModelCredentialFields provides fields for creating/updating customer model credentials.
type ProviderModelCredentialFields struct {
	ID              string
	TenantID        *string
	ProviderName    *string
	ModelName       *string
	ModelType       *string
	CredentialName  *string
	EncryptedConfig *string
}

// =============================================================================
// Provider Models (provider_models table)
// =============================================================================

// ProviderModel represents a provider model in Dify database.
type ProviderModel struct {
	ID           string
	TenantID     string
	ProviderName string
	ModelName    string
	ModelType    string
	IsValid      bool
	CredentialID string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ProviderModelSelector provides filtering options for provider model queries.
type ProviderModelSelector struct {
	ID                   *string
	IDIn                 []string
	IDNotEQ              *string
	TenantID             *string
	TenantIDIn           []string
	TenantIDNotIn        []string
	ProviderName         *string
	ProviderNameIn       []string
	ProviderNameContains *string
	ModelName            *string
	ModelNameIn          []string
	ModelNameContains    *string
	ModelType            *string
	ModelTypeIn          []string
	ModelTypeContains    *string
	CredentialID         *string
	CredentialIDIn       []string
	CredentialIDNotIn    []string
}

// ProviderModelFields provides fields for creating/updating provider models.
type ProviderModelFields struct {
	TenantID     *string
	ProviderName *string
	ModelName    *string
	ModelType    *string
	IsValid      *bool
	CredentialID *string
}

type ModelType string

const (
	ModelTypeLLM           ModelType = "llm"
	ModelTypeTextEmbedding ModelType = "text-embedding"
	ModelTypeRerank        ModelType = "rerank"
	ModelTypeSpeech2Text   ModelType = "speech2text"
	ModelTypeTTS           ModelType = "tts"
	ModelTypeModeration    ModelType = "moderation"
)

var validModelTypes = map[ModelType]struct{}{
	ModelTypeLLM:           {},
	ModelTypeTextEmbedding: {},
	ModelTypeRerank:        {},
	ModelTypeSpeech2Text:   {},
	ModelTypeTTS:           {},
	ModelTypeModeration:    {},
}

func IsValidModelType(m ModelType) bool {
	_, ok := validModelTypes[m]
	return ok
}

var legacyToCanonical = map[ModelType]ModelType{
	"text-generation": ModelTypeLLM,
	"embeddings":      ModelTypeTextEmbedding,
	"reranking":       ModelTypeRerank,
}

func NormalizeModelType(m ModelType) ModelType {
	if canonical, ok := legacyToCanonical[m]; ok {
		return canonical
	}
	return m
}

// =============================================================================
// Load Balancing Model Configs (load_balancing_model_configs table)
// =============================================================================

// CredentialSourceType identifies which credential table an
// load_balancing_model_configs.credential_id resolves against.
type CredentialSourceType string

const (
	CredentialSourceTypeProvider    CredentialSourceType = "provider"
	CredentialSourceTypeCustomModel CredentialSourceType = "custom_model"
)

// =============================================================================
// Providers (providers table)
// =============================================================================

// Provider represents a provider entry in Dify database.
type Provider struct {
	ID           string
	TenantID     string
	ProviderName string
	ProviderType string
	IsValid      bool
	CredentialID string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ProviderSelector provides filtering options for provider queries.
type ProviderSelector struct {
	ID             *string
	TenantID       *string
	ProviderName   *string
	ProviderType   *string
	CredentialID   *string
	CredentialIDIn []string
}

// ProviderFields provides fields for creating/updating providers.
type ProviderFields struct {
	TenantID     *string
	ProviderName *string
	ProviderType *string
	IsValid      *bool
	CredentialID *string
}

// =============================================================================
// App Model Config (app_model_configs table)
// =============================================================================

// AppModelConfig represents an app model config in Dify database.
type AppModelConfig struct {
	ID                string
	AppID             string
	Provider          string
	Model             string
	Configs           string
	AgentMode         string
	AppIcon           string
	AppName           string
	AppIconBackground string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// AppModelConfigSelector provides filtering options for app model config queries.
type AppModelConfigSelector struct {
	ID                string
	IDIn              []string
	AppID             string
	Provider          string
	Model             string
	Configs           string
	AgentMode         string
	AgentModeContains string
}

// =============================================================================
// Helper Functions
// =============================================================================

// MapToJSON converts a map to JSON string
func MapToJSON(m map[string]any) (string, error) {
	if m == nil {
		return "{}", nil
	}
	bytes, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}
