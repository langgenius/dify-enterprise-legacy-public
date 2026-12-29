package credential

import (
	"time"

	"github.com/go-kratos/kratos/v3/errors"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

// Credential represents the core enterprise credential entity.
type Credential struct {
	ID                    string
	DisplayName           string
	PluginName            string
	PluginVersion         string
	PluginID              string
	PluginIcon            string
	PluginIconDark        string
	PluginArgs            map[string]any
	GeneralModel          v1.GeneralModel
	CustomModelArgs       map[string]any
	EncryptedToken        string
	CreatedAt             time.Time
	UpdatedAt             time.Time
	Type                  v1.CredentialType
	CredentialTenantJoins []*TenantJoin
	AllocatedWorkspace    []*workspace.Workspace
	UsedWorkspace         []*workspace.Workspace
	CustomerModelName     string
	CustomerModelType     plugin_entities.ModelType
	IsAllTenant           bool
	ProvisioningHash      string
	LastRotationOperation string
	LastRotationHash      string
	ExpectedRevision      *time.Time
	ValidationTenantID    string
}

func (c *Credential) SetCustomModelArgs() {
	if c.GeneralModel == v1.GeneralModel_GENERAL_MODEL_CUSTOMER {
		c.CustomModelArgs = map[string]any{
			"model":      c.CustomerModelName,
			"model_type": string(c.CustomerModelType),
		}
	}
}

func (c *Credential) GetCustomModelArgs() {
	if c.GeneralModel == v1.GeneralModel_GENERAL_MODEL_CUSTOMER {
		c.CustomerModelName = c.CustomModelArgs["model"].(string)
		c.CustomerModelType = plugin_entities.ModelType(c.CustomModelArgs["model_type"].(string))
	}
}

// TenantJoin represents the credential-to-workspace allocation.
// This is a simplified view used within the Credential entity.
type TenantJoin struct {
	ID               string
	DisplayName      string
	AllocatedTenant  string
	CredentialID     string
	DifyCredentialId string
	Workspace        *workspace.Workspace
}

// Selector provides filtering options for credential queries.
type Selector struct {
	Name           string
	Type           v1.CredentialType
	PluginNames    []string
	PluginIDs      []string
	NotPluginIDs   []string
	CredentialIDs  []string
	PluginVersions []string
	CustomModels   bool
}

// ListOption provides pagination and filtering options for listing credentials.
type ListOption struct {
	pagination.PageOption
	Selector *Selector
}

// Pagination represents pagination metadata for list responses.
type Pagination = pagination.Pagination

// ListCredentialGroupByPluginItem represents a group of credentials by plugin.
type ListCredentialGroupByPluginItem struct {
	PluginID       string
	PluginName     string
	PluginIcon     string
	PluginIconDark string
	Credentials    []*Credential
}

// ListAllWithGroupByPluginResult represents the result of listing credentials grouped by plugin.
type ListAllWithGroupByPluginResult struct {
	Items      []*ListCredentialGroupByPluginItem
	Pagination *Pagination
}

// Errors
var (
	ErrInvalidID          = errors.BadRequest("INVALID_UUID", "invalid id")
	ErrCredentialNotFound = errors.NotFound("CREDENTIAL_NOT_FOUND", "credential not found")
	ErrRevisionConflict   = errors.Conflict("CREDENTIAL_REVISION_CONFLICT", "credential was modified")
)
