package biz

import (
	"time"
)

type LoadBalancingModelConfigSelector struct {
	ID      *string
	IDIn    []string
	IDNotEQ *string

	ProviderName         *string
	ProviderNameIn       []string
	ProviderNameNotIn    []string
	ProviderNameContains *string

	TenantID      *string
	TenantIDIn    []string
	TenantIDNotIn []string

	ModelName         *string
	ModelNameIn       []string
	ModelNameContains *string

	ModelType         *string
	ModelTypeIn       []string
	ModelTypeContains *string

	Name            *string
	NameIn          []string
	NameContains    *string
	NameNotContains *string

	CredentialID      *string
	CredentialIDIn    []string
	CredentialIDNotIn []string

	CredentialSourceType      *string
	CredentialSourceTypeIn    []string
	CredentialSourceTypeNotIn []string
}

type LoadBalancingModelConfigFields struct {
	TenantID             *string
	ProviderName         *string
	ModelName            *string
	ModelType            *string
	Name                 *string
	EncryptedConfig      *string
	CredentialID         *string
	CredentialSourceType *string
}

type LoadBalancingModelConfig struct {
	ID                   string    `json:"id"`
	TenantID             string    `json:"tenant_id"`
	ProviderName         string    `json:"provider_name"`
	ModelName            string    `json:"model_name"`
	ModelType            string    `json:"model_type"`
	Name                 string    `json:"name"`
	EncryptedConfig      string    `json:"encrypted_config"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
	CredentialID         string    `json:"credential_id"`
	CredentialSourceType string    `json:"credential_source_type"`
}
