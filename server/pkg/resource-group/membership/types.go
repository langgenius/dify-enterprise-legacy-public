package membership

import (
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

// ListOption provides pagination and filtering options for listing apps in a resource group.
type ListOption struct {
	pagination.PageOption
	Selector  *Selector
	SortBy    v1.SortField
	SortOrder v1.SortOrder
}

// Selector provides filtering options for membership queries.
type Selector struct {
	AppName       string // partial case-insensitive match
	WorkspaceID   string // exact match
	WorkspaceName string // exact case-insensitive match; honoured by ListAllByGroupIDRaw only
	NameQuery     string // partial case-insensitive match across AppName OR WorkspaceName;
	// ANDed with the other selector fields when multiple are set.
	// Honoured by ListAllByGroupIDRaw only.
}

// Pagination represents pagination metadata for list responses.
type Pagination = pagination.Pagination
