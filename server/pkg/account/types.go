package account

import (
	"time"

	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

// MemberStatus 成员状态
type MemberStatus string

const (
	MemberStatusActive  MemberStatus = "active"
	MemberStatusBanned  MemberStatus = "banned"
	MemberStatusPending MemberStatus = "pending"
)

// IsValid 验证成员状态是否有效
func (s MemberStatus) IsValid() bool {
	switch s {
	case MemberStatusActive, MemberStatusBanned, MemberStatusPending:
		return true
	}
	return false
}

func (s MemberStatus) String() string {
	return string(s)
}

// WorkspaceMemberRole 工作区成员角色
type WorkspaceMemberRole string

const (
	WorkspaceMemberRoleOwner  WorkspaceMemberRole = "owner"
	WorkspaceMemberRoleAdmin  WorkspaceMemberRole = "admin"
	WorkspaceMemberRoleEditor WorkspaceMemberRole = "editor"
	WorkspaceMemberRoleNormal WorkspaceMemberRole = "normal"
)

// IsValid 验证工作区成员角色是否有效
func (r WorkspaceMemberRole) IsValid() bool {
	switch r {
	case WorkspaceMemberRoleOwner, WorkspaceMemberRoleAdmin,
		WorkspaceMemberRoleEditor, WorkspaceMemberRoleNormal:
		return true
	}
	return false
}

// IsAccess 判断角色是否有访问权限（owner, admin, editor）
func (r WorkspaceMemberRole) IsAccess() bool {
	return r == WorkspaceMemberRoleOwner || r == WorkspaceMemberRoleAdmin || r == WorkspaceMemberRoleEditor
}

// CanUpdate 判断角色是否有更新权限
func (r WorkspaceMemberRole) CanUpdate() bool {
	return r.IsAccess()
}

func (r WorkspaceMemberRole) String() string {
	return string(r)
}

type Account struct {
	ID               string
	Email            string
	Name             string
	Status           string
	CreatedAt        time.Time
	LastActiveAt     time.Time
	Password         string
	PasswordSalt     string
	Workspaces       []*AccountInWorkspace
	OwnsAnyWorkspace bool
	LastLoginIp      string
}

type AccountInWorkspace struct {
	TenantID   string
	TenantName string
	Role       string
	Current    bool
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
	Email       string
	Status      string
	WorkspaceID string
	GroupName   string
	GroupID     string
}

type Pagination = pagination.Pagination

type EndUser struct {
	ID             string
	TenantID       string
	Name           string
	AppID          string
	Type           string
	ExternalUserID string
	IsAnonymous    bool
	SessionID      string
	CreatedAt      time.Time
	UpdatedAt      time.Time
	EndUserJwt     EndUserJwt
}

type EndUserJwt struct {
	AppID  string
	SiteID string
}

type AccountData struct {
	ID     string
	Name   string
	Email  string
	Avatar string
}

type AccountList struct {
	Items []*Account
}
