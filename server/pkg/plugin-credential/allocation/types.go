package allocation

import (
	"time"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

// TenantJoin represents the credential-to-workspace allocation relationship.
type TenantJoin struct {
	ID               string
	DisplayName      string
	AllocatedTenant  string
	CredentialID     string
	DifyCredentialId string
	CreatedAt        time.Time
	UpdatedAt        time.Time
	Workspace        *workspace.Workspace
	// Admin jobs need a retry-safe ID even for credentials created in the dashboard.
	UseStableProjectionID bool `json:"-"`
}

// Selector provides filtering options for tenant join queries.
type Selector struct {
	ID               string
	CredentialID     string
	AllocatedTenant  string
	TenantID         string // Alias for AllocatedTenant, for consumer convenience
	DifyCredentialId string
}

// ListOption provides pagination and filtering options for listing tenant joins.
type ListOption struct {
	pagination.PageOption
	Selector *Selector
}

// Pagination represents pagination metadata for list responses.
type Pagination = pagination.Pagination

// Errors
var (
	ErrInvalidID          = errors.BadRequest("INVALID_UUID", "invalid id")
	ErrTenantJoinNotFound = errors.NotFound("CREDENTIAL_TENANT_JOIN_NOT_FOUND", "credential tenant join not found")
)
