package workspace

import (
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

type Workspace struct {
	ID               string
	Name             string
	Status           string
	CreatedAt        time.Time
	Owner            *account.Account
	EncryptPublicKey string
}

// IsActive reports whether the workspace is in the normal (non-archived) state.
func (w *Workspace) IsActive() bool {
	if w == nil {
		return false
	}
	return w.Status == WorkspaceStatusNormal.String()
}

type WorkspaceList struct {
	Items []*Workspace
}

type ListOption struct {
	pagination.PageOption
	Selector *Selector
}

// Use NewListOption to create a new ListOption whenever possible
func NewListOption(pageOption pagination.PageOption, selector *Selector) ListOption {
	return ListOption{
		PageOption: pagination.NormalizePageOption(pageOption, 10),
		Selector:   selector,
	}
}

type Selector struct {
	Name         string
	Status       string
	WorkspaceID  string
	WorkspaceIDs []uuid.UUID
}

type Pagination = pagination.Pagination

// WorkspaceStatus 工作区状态
type WorkspaceStatus string

const (
	WorkspaceStatusNormal  WorkspaceStatus = "normal"
	WorkspaceStatusArchive WorkspaceStatus = "archive"
)

// IsValid 验证工作区状态是否有效
func (s WorkspaceStatus) IsValid() bool {
	return s == WorkspaceStatusNormal || s == WorkspaceStatusArchive
}

func (s WorkspaceStatus) String() string {
	return string(s)
}

// WorkspacePermissionData holds permission flags for a workspace
type WorkspacePermissionData struct {
	AllowMemberInvite  bool `json:"allow_member_invite"`
	AllowOwnerTransfer bool `json:"allow_owner_transfer"`
}

// WorkspacePermission represents workspace permission settings
type WorkspacePermission struct {
	ID          string
	WorkspaceID string
	Permissions WorkspacePermissionData
}

// DefaultWorkspacePermission provides default permission settings
var DefaultWorkspacePermission = WorkspacePermissionData{
	AllowMemberInvite:  true,
	AllowOwnerTransfer: true,
}
