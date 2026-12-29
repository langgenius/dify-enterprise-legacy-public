package group

import "github.com/langgenius/dify-enterprise/pkg/pagination"

// ListOption provides pagination and filtering options for listing resource groups.
type ListOption struct {
	pagination.PageOption
	Selector *Selector
}

// Selector provides filtering options for resource group queries.
type Selector struct {
	Name    string
	Enabled *bool
}

// Pagination represents pagination metadata for list responses.
type Pagination = pagination.Pagination
