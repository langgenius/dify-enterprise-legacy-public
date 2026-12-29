package biz

import (
	"context"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/account"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

// DefaultWorkspaceUsecase manages the global default workspace setting
// and provides best-effort auto-join logic for newly created members.
type DefaultWorkspaceUsecase struct {
	sysConfigRepo  sysconf.SysConfigRepo
	workspaceRepo  workspace.WorkspaceRepo
	memberRepo     account.MemberRepo
	difyClient     difyclient.DifyInterface
	rbacMemberRole rbacclient.MemberRoleClient
	logger         *slog.Logger
}

func NewDefaultWorkspaceUsecase(
	sysConfigRepo sysconf.SysConfigRepo,
	workspaceRepo workspace.WorkspaceRepo,
	memberRepo account.MemberRepo,
	rbacMemberRole rbacclient.MemberRoleClient,
	logger *slog.Logger,
	c *conf.Server,
) *DefaultWorkspaceUsecase {
	timeout := difyclient.DefaultTimeout
	if c.Dify.GetTimeout() != nil {
		timeout = c.Dify.GetTimeout().AsDuration()
	}
	clientset, err := difyclient.NewForConfig(&difyclient.DifyConfig{
		Endpoint: c.Dify.Endpoint,
		ApiKey:   c.Dify.ApiKey,
		Timeout:  timeout,
	})
	if err != nil {
		panic(err)
	}
	return &DefaultWorkspaceUsecase{
		sysConfigRepo:  sysConfigRepo,
		workspaceRepo:  workspaceRepo,
		memberRepo:     memberRepo,
		difyClient:     clientset,
		rbacMemberRole: rbacMemberRole,
		logger:         logger,
	}
}

// GetDefaultWorkspaceID returns the configured default workspace ID.
// Returns empty string if not configured.
func (uc *DefaultWorkspaceUsecase) GetDefaultWorkspaceID(ctx context.Context) (string, error) {
	val, err := sysconf.GetOrDefault(ctx, uc.sysConfigRepo, sysconf.DEFAULT_WORKSPACE_ID)
	if err != nil {
		return "", err
	}
	return *val, nil
}

// GetDefaultWorkspace returns the default workspace details, or nil if not configured.
func (uc *DefaultWorkspaceUsecase) GetDefaultWorkspace(ctx context.Context) (*workspace.Workspace, error) {
	id, err := uc.GetDefaultWorkspaceID(ctx)
	if err != nil {
		return nil, err
	}
	if id == "" {
		return nil, nil
	}
	ws, err := uc.workspaceRepo.FindByID(ctx, id)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return ws, nil
}

// SetDefaultWorkspace sets the given workspace as the global default.
// Validates that the workspace exists and is not archived.
func (uc *DefaultWorkspaceUsecase) SetDefaultWorkspace(ctx context.Context, workspaceID string) error {
	if workspaceID == "" {
		return errors.ErrorInvalidArgument
	}

	ws, err := uc.workspaceRepo.FindByID(ctx, workspaceID)
	if err != nil {
		if data.IsNotFound(err) {
			return errors.ErrorWorkspaceNotFound
		}
		return err
	}
	if ws.Status == workspace.WorkspaceStatusArchive.String() {
		return errors.ErrorCannotSetArchivedAsDefault
	}

	userID := extractUserIDOrNil(ctx)
	return sysconf.SetWithUserId(ctx, uc.sysConfigRepo, sysconf.DEFAULT_WORKSPACE_ID, &workspaceID, userID)
}

// ClearDefaultWorkspace removes the default workspace setting.
func (uc *DefaultWorkspaceUsecase) ClearDefaultWorkspace(ctx context.Context) error {
	userID := extractUserIDOrNil(ctx)
	empty := ""
	return sysconf.SetWithUserId(ctx, uc.sysConfigRepo, sysconf.DEFAULT_WORKSPACE_ID, &empty, userID)
}

// extractUserIDOrNil attempts to extract the user ID from context (JWT claims).
// Returns uuid.Nil string if extraction fails (e.g. background tasks, unauthenticated context).
func extractUserIDOrNil(ctx context.Context) string {
	userID, err := getUserIDFromCtx(ctx)
	if err != nil || userID == "" {
		return uuid.Nil.String()
	}
	return userID
}

// IsDefaultWorkspace checks whether the given workspace ID is the current default.
func (uc *DefaultWorkspaceUsecase) IsDefaultWorkspace(ctx context.Context, workspaceID string) (bool, error) {
	defaultID, err := uc.GetDefaultWorkspaceID(ctx)
	if err != nil {
		return false, err
	}
	return defaultID != "" && defaultID == workspaceID, nil
}

// TryAddToDefaultWorkspace attempts to add the given account to the configured
// default workspace (if any). This is a best-effort operation: any failure is
// logged but does not propagate to the caller.
//
// Unlike TryJoinDefaultWorkspace, this method does NOT require the account to
// have zero workspace memberships. It is meant for flows that create a personal
// workspace but still want the user to also be a member of the default one.
func (uc *DefaultWorkspaceUsecase) TryAddToDefaultWorkspace(ctx context.Context, accountID string, current bool) {
	// Get the default workspace ID
	defaultID, err := uc.GetDefaultWorkspaceID(ctx)
	if err != nil {
		uc.logger.Warn("failed to read default workspace ID", "account_id", accountID, "error", err)
		return
	}
	if defaultID == "" {
		// No default workspace configured
		return
	}

	// Validate the workspace exists and is not archived
	ws, err := uc.workspaceRepo.FindByID(ctx, defaultID)
	if err != nil {
		uc.logger.Warn("default workspace not found, skipping auto-join", "workspace_id", defaultID, "account_id", accountID, "error", err)
		return
	}
	if ws.Status == workspace.WorkspaceStatusArchive.String() {
		uc.logger.Warn("default workspace is archived, skipping auto-join", "workspace_id", defaultID, "account_id", accountID)
		return
	}
	aiws, err := uc.workspaceRepo.FindByAccountID(ctx, accountID)
	if err != nil {
		uc.logger.Warn("failed to query account workspaces for default join", "workspace_id", defaultID, "account_id", accountID, "error", err)
		return
	}
	for _, aiw := range aiws {
		if aiw.TenantID == defaultID {
			return
		}
	}

	// Join the default workspace with role=normal.
	// Note: current=false is intentionally supported for flows that already
	// created a personal workspace and should keep that as current.
	joined, err := uc.joinDefaultWorkspace(ctx, accountID, defaultID, current)
	if err != nil {
		uc.logger.Warn("failed to auto-join default workspace", "workspace_id", defaultID, "account_id", accountID, "error", err)
		return
	}
	if joined {
		uc.logger.Info("account auto-joined default workspace", "workspace_id", defaultID, "account_id", accountID, "current", current)
	}
}

func (uc *DefaultWorkspaceUsecase) joinDefaultWorkspace(ctx context.Context, accountID, workspaceID string, current bool) (bool, error) {
	acc, err := uc.memberRepo.FindByID(ctx, accountID)
	if err != nil {
		return false, err
	}
	err = uc.difyClient.APIV1().Workspace().JoinMember(ctx, gen.WorkspaceMemberPayload{
		WorkspaceId: workspaceID,
		AccountId:   accountID,
		Email:       acc.Email,
		Role:        new(account.WorkspaceMemberRoleNormal.String()),
		Current:     new(current),
	})
	if err != nil {
		return false, err
	}
	if err := uc.assignNormalRBACRole(ctx, workspaceID, accountID); err != nil {
		return false, err
	}
	return true, nil
}

func (uc *DefaultWorkspaceUsecase) assignNormalRBACRole(ctx context.Context, workspaceID, accountID string) error {
	if uc.rbacMemberRole == nil {
		return errors.ErrorInvalidWorkspaceMemberRole
	}

	roles, err := uc.rbacMemberRole.ListRoles(ctx, workspaceID, "")
	if err != nil {
		return err
	}
	for _, role := range roles {
		if role == nil || !strings.EqualFold(role.RoleTag, account.WorkspaceMemberRoleNormal.String()) {
			continue
		}
		_, err := uc.rbacMemberRole.ReplaceMemberRoles(ctx, workspaceID, "", accountID, []string{role.Id})
		return err
	}
	return errors.ErrorInvalidWorkspaceMemberRole
}

// TryJoinDefaultWorkspace attempts to add the given account to the default workspace
// if the account currently has no workspace memberships. This is a best-effort operation:
// any failure is logged but does not propagate to the caller.
func (uc *DefaultWorkspaceUsecase) TryJoinDefaultWorkspace(ctx context.Context, accountID string) {
	// Check if account already belongs to any workspace
	aiws, err := uc.workspaceRepo.FindByAccountID(ctx, accountID)
	if err != nil {
		uc.logger.Warn("failed to query account workspaces for default join", "account_id", accountID, "error", err)
		return
	}
	if len(aiws) > 0 {
		// Already has workspace(s), nothing to do
		return
	}

	joined, err := uc.JoinDefaultWorkspace(ctx, accountID)
	if err != nil {
		uc.logger.Warn("failed to auto-join default workspace", "account_id", accountID, "error", err)
		return
	}
	if joined {
		uc.logger.Info("account auto-joined default workspace", "account_id", accountID)
	}
}

func (uc *DefaultWorkspaceUsecase) JoinDefaultWorkspace(ctx context.Context, accountID string) (bool, error) {
	defaultID, err := uc.GetDefaultWorkspaceID(ctx)
	if err != nil {
		return false, err
	}
	if defaultID == "" {
		return false, nil
	}
	ws, err := uc.workspaceRepo.FindByID(ctx, defaultID)
	if err != nil {
		if data.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	if ws.Status == workspace.WorkspaceStatusArchive.String() {
		return false, nil
	}
	_, err = uc.joinDefaultWorkspace(ctx, accountID, defaultID, true)
	if err != nil {
		return false, err
	}
	return true, nil
}
