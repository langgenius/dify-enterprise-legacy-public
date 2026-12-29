package biz

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type SysUser struct {
	ID        string
	Email     string
	Avatar    string
	Name      string
	Status    string
	CreatedAt time.Time
}

type MemberGroup struct {
	ID   string
	Name string
}

type ModelCredentialJobAuditContext struct {
	Operation     string
	PluginID      string
	PluginVersion string
	WorkspaceIDs  []uuid.UUID
	Total         int
	Counts        map[string]int
}

type EnterpriseRepo interface {
	GetSysUserByID(ctx context.Context, userID string) (*SysUser, error)
	GetSysUserByEmail(ctx context.Context, email string) (*SysUser, error)
	GetMemberGroupByID(ctx context.Context, groupID string) (*MemberGroup, error)
	GetModelCredentialJobAuditContexts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*ModelCredentialJobAuditContext, error)
}
