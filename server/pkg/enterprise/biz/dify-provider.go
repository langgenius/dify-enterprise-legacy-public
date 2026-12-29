package biz

import (
	"context"
	"time"

	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
)

type Provider struct {
	ID           string    `json:"id"`
	TenantID     string    `json:"tenant_id"`
	ProviderName string    `json:"provider_name"`
	ProviderType string    `json:"provider_type"`
	IsValid      bool      `json:"is_valid"`
	CredentialID string    `json:"credential_id"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type ProviderSelector struct {
	ID             string   `json:"id"`
	TenantID       string   `json:"tenant_id"`
	ProviderName   string   `json:"provider_name"`
	ProviderType   string   `json:"provider_type"`
	CredentialID   string   `json:"credential_id"`
	CredentialIDIn []string `json:"credential_id_in"`
}

type ProviderFields struct {
	TenantID     *string `json:"tenant_id"`
	ProviderName *string `json:"provider_name"`
	ProviderType *string `json:"provider_type"`
	CredentialID *string `json:"credential_id"`
}

type ProviderRepo interface {
	Get(ctx context.Context, selector *ProviderSelector) (*Provider, error)
	Create(ctx context.Context, provider *Provider) (*Provider, error)
	Update(ctx context.Context, selector *ProviderSelector, fields *ProviderFields) error
	Delete(ctx context.Context, selector *ProviderSelector) error
	Exists(ctx context.Context, selector *ProviderSelector) (bool, error)

	CreateWithTx(ctx context.Context, tx *dify_ent.Tx, provider *Provider) (*Provider, error)
	DeleteWithTx(ctx context.Context, tx *dify_ent.Tx, selector *ProviderSelector) error
	UpdateWithTx(ctx context.Context, tx *dify_ent.Tx, selector *ProviderSelector, fields *ProviderFields) error
	ListWithoutPagination(ctx context.Context, selector *ProviderSelector) ([]*Provider, error)
}
