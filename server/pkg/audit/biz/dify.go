package biz

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type Account struct {
	ID           uuid.UUID
	Email        string
	Avatar       string
	Name         string
	Status       string
	CreatedAt    time.Time
	LastActiveAt time.Time
}

type Tenant struct {
	ID        uuid.UUID
	Name      string
	Status    string
	CreatedAt time.Time
}

type TenantAccountJoin struct {
	TenantID  uuid.UUID
	AccountID uuid.UUID
	Role      string
	InvitedBy uuid.UUID
	Current   bool
	CreatedAt time.Time
}

type TenantAccountJoinSelector struct {
	TenantID  uuid.UUID
	AccountID uuid.UUID
	InvitedBy uuid.UUID
	Role      *string
}

type App struct {
	ID        uuid.UUID
	TenantID  uuid.UUID
	Name      string
	Mode      string
	CreatedAt time.Time
	UpdatedAt time.Time
	CreatedBy uuid.UUID
}

type Site struct {
	ID        uuid.UUID
	AppID     uuid.UUID
	Code      string
	Title     string
	CreatedAt time.Time
	UpdatedAt time.Time
	CreatedBy uuid.UUID
}

type Dataset struct {
	ID        uuid.UUID
	TenantID  uuid.UUID
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
	CreatedBy uuid.UUID
}

type Document struct {
	ID          uuid.UUID
	DatasetID   uuid.UUID
	TenantID    uuid.UUID
	CreatedFrom string
	CreatedBy   uuid.UUID
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Name        string
	FileID      string
}

type DifyApiToken struct {
	ID         uuid.UUID
	AppID      uuid.UUID
	TenantID   uuid.UUID
	Type       string
	Token      string
	LastUsedAt time.Time
	CreatedAt  time.Time
}

type DifyRepo interface {
	GetTenantByID(ctx context.Context, tenantID string) (*Tenant, error)
	GetAccountByID(ctx context.Context, userID string) (*Account, error)
	GetAccountByEmail(ctx context.Context, email string) (*Account, error)
	GetAppByID(ctx context.Context, appID string) (*App, error)
	GetSiteByID(ctx context.Context, siteID string) (*Site, error)
	GetDatasetByID(ctx context.Context, datasetID string) (*Dataset, error)
	GetDocumentByID(ctx context.Context, documentID string) (*Document, error)
	GetApiTokenByID(ctx context.Context, tokenID string) (*DifyApiToken, error)
	ListTenantAccountJoin(ctx context.Context, selector *TenantAccountJoinSelector) ([]*TenantAccountJoin, error)
}
