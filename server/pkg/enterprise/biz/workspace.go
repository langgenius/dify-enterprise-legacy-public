package biz

import (
	"context"
	stderrors "errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/account"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/credentialsync"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/pluginsync"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/util/scheduler"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

type AppDeployWorkspaceLifecycle interface {
	PrepareWorkspaceDeletion(ctx context.Context, workspaceID uuid.UUID) (bool, error)
}

type WorkspaceUsecase struct {
	repo               workspace.WorkspaceRepo
	memberRepo         account.MemberRepo
	permissionRepo     workspace.WorkspacePermissionRepo
	rbacOwner          rbacclient.WorkspaceOwnerClient
	rbacMemberRole     rbacclient.MemberRoleClient
	logger             *slog.Logger
	difyClient         difyclient.DifyInterface
	difyRedis          *redisutil.DifyRedis
	serverConf         *conf.Server
	defaultWorkspace   *DefaultWorkspaceUsecase
	appDeployLifecycle AppDeployWorkspaceLifecycle
}

func NewWorkspaceUsecase(
	repo workspace.WorkspaceRepo,
	memberRepo account.MemberRepo,
	permissionRepo workspace.WorkspacePermissionRepo,
	rbacOwner rbacclient.WorkspaceOwnerClient,
	rbacMemberRole rbacclient.MemberRoleClient,
	logger *slog.Logger,
	c *conf.Server,
	difyRedis *redisutil.DifyRedis,
	defaultWorkspace *DefaultWorkspaceUsecase,
	appDeployLifecycle AppDeployWorkspaceLifecycle,
) *WorkspaceUsecase {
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

	return &WorkspaceUsecase{
		repo:               repo,
		memberRepo:         memberRepo,
		permissionRepo:     permissionRepo,
		rbacOwner:          rbacOwner,
		rbacMemberRole:     rbacMemberRole,
		logger:             logger,
		difyClient:         clientset,
		difyRedis:          difyRedis,
		serverConf:         c,
		defaultWorkspace:   defaultWorkspace,
		appDeployLifecycle: appDeployLifecycle,
	}
}

type WorkspaceMeta struct {
	Name   string `json:"name" binding:"required"`
	Email  string `json:"email" binding:"required"`
	Status string `json:"status" binding:"required,oneof=normal archive"`
}

type WorkspaceJoinReq struct {
	Email       string
	Role        string
	RbacRole    string
	WorkspaceID string
}

func (w *WorkspaceUsecase) List(ctx context.Context, req workspace.ListOption) (workspace.WorkspaceList, workspace.Pagination, error) {
	ws, pagination, err := w.repo.ListAll(ctx, req)
	if err != nil {
		return workspace.WorkspaceList{}, workspace.Pagination{}, err
	}
	return workspace.WorkspaceList{
		Items: ws,
	}, *pagination, nil
}

func (w *WorkspaceUsecase) Get(ctx context.Context, id string) (*workspace.Workspace, error) {
	ws, err := w.repo.FindByID(ctx, id)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, errors.ErrorWorkspaceNotFound
		}
		return nil, err
	}
	owner, _ := w.repo.GetTenantOwnerByTenantID(ctx, ws.ID)
	ws.Owner = owner

	return ws, nil
}

func (w *WorkspaceUsecase) Create(ctx context.Context, req WorkspaceMeta) (*workspace.Workspace, error) {
	member, err := w.memberRepo.FindByEmail(ctx, req.Email)
	if err != nil {
		return nil, err
	}

	ws, err := w.difyClient.APIV1().Workspace().Create(ctx, gen.WorkspaceCreatePayload{
		Name:       req.Name,
		OwnerEmail: req.Email,
	})
	if err != nil {
		return nil, err
	}

	// Queue credential sync task for new workspace
	workspaceID := ws.Id
	if w.rbacOwner != nil {
		if err := w.rbacOwner.BootstrapAndBindWorkspaceOwner(ctx, workspaceID, member.ID); err != nil {
			return nil, err
		}
	}
	if err := credentialsync.QueueWorkspaceSyncTask(ctx, w.difyRedis, workspaceID, "workspace_create", w.logger); err != nil {
		// Don't fail workspace creation if queueing fails
		w.logger.Warn("Failed to queue credential sync for new workspace", "workspace_id", workspaceID, "error", err)
	}

	return &workspace.Workspace{
		ID:     ws.Id,
		Status: ws.Status,
		Name:   ws.Name,
		Owner: &account.Account{
			ID:    member.ID,
			Email: req.Email,
			Name:  member.Name,
		},
	}, nil
}

func (w *WorkspaceUsecase) Update(ctx context.Context, ws *workspace.Workspace) error {
	if ws.Status == workspace.WorkspaceStatusArchive.String() {
		isDefault, err := w.defaultWorkspace.IsDefaultWorkspace(ctx, ws.ID)
		if err != nil {
			w.logger.Warn("failed to check default workspace during update", "workspace_id", ws.ID, "error", err)
		}
		if isDefault {
			return errors.ErrorCannotModifyDefaultWorkspace
		}
	}

	return w.repo.Update(ctx, ws)
}

func (w *WorkspaceUsecase) Delete(ctx context.Context, id string) (*workspace.Workspace, error) {
	// Protect default workspace from being deleted
	isDefault, err := w.defaultWorkspace.IsDefaultWorkspace(ctx, id)
	if err != nil {
		w.logger.Warn("failed to check default workspace during delete", "workspace_id", id, "error", err)
	}
	if isDefault {
		return nil, errors.ErrorCannotModifyDefaultWorkspace
	}
	if err := prepareAppDeployWorkspaceDeletion(ctx, w.appDeployLifecycle, id); err != nil {
		return nil, err
	}
	if w.serverConf.GetEnterprise().GetCleanupWorkspaceResources() {
		if err := w.difyClient.APIV1().Workspace().CleanupResources(ctx, id); err != nil {
			return nil, err
		}
	}

	err = w.repo.Delete(ctx, id)
	if err != nil {
		return nil, err
	}

	if err := credentialsync.QueueWorkspaceCleanupTask(ctx, w.difyRedis, id, "workspace_delete", w.logger); err != nil {
		w.logger.Warn("Failed to queue credential cleanup task", "workspace_id", id, "error", err)
	}

	if err := pluginsync.QueueWorkspaceUninstallTask(ctx, w.difyRedis, id, "workspace_delete", w.logger); err != nil {
		w.logger.Warn("Failed to queue plugin uninstall task", "workspace_id", id, "error", err)
	}

	return &workspace.Workspace{
		ID: id,
	}, nil
}

func prepareAppDeployWorkspaceDeletion(ctx context.Context, lifecycle AppDeployWorkspaceLifecycle, rawID string) error {
	workspaceID, err := uuid.Parse(rawID)
	if err != nil {
		return errors.ErrorInvalidID
	}
	prepared, err := lifecycle.PrepareWorkspaceDeletion(ctx, workspaceID)
	if err != nil {
		return err
	}
	if !prepared {
		return errors.ErrorWorkspaceHasActiveAppDeployments
	}
	return nil
}

func (w *WorkspaceUsecase) Join(ctx context.Context, req WorkspaceJoinReq) error {
	acc, err := w.memberRepo.FindByEmail(ctx, req.Email)
	if err != nil {
		return err
	}

	role := strings.TrimSpace(req.Role)
	rbacRole := strings.TrimSpace(req.RbacRole)

	memberships, err := w.repo.FindByAccountID(ctx, acc.ID)
	if err != nil {
		return err
	}
	workspaceID := req.WorkspaceID
	if id, err := uuid.Parse(workspaceID); err == nil {
		workspaceID = id.String()
	}
	var existingMembership *account.AccountInWorkspace
	for _, membership := range memberships {
		if membership.TenantID == workspaceID {
			existingMembership = membership
			break
		}
	}

	if rbacRole == "" || rbacclient.IsNil(w.rbacMemberRole) || rbacclient.IsNil(w.rbacOwner) {
		if !IsValidWorkspaceMemberRole(role) {
			return errors.ErrorInvalidWorkspaceMemberRole
		}
		if role == account.WorkspaceMemberRoleOwner.String() {
			return errors.ErrorCannotJoinAsOwner
		}
		if existingMembership != nil {
			return errors.ErrorMemberAlreadyJoined
		}
		return w.difyClient.APIV1().Workspace().JoinMember(ctx, gen.WorkspaceMemberPayload{
			WorkspaceId: req.WorkspaceID,
			AccountId:   acc.ID,
			Email:       req.Email,
			Role:        new(role),
		})
	}

	isOwner, err := w.rbacOwner.IsOwnerRole(ctx, req.WorkspaceID, rbacRole)
	if err != nil {
		return err
	}
	if isOwner {
		return errors.ErrorCannotJoinAsOwner
	}
	if existingMembership != nil && existingMembership.Role == account.WorkspaceMemberRoleOwner.String() {
		return errors.ErrorWorkspaceOwnerTransferRequired
	}

	actorID, err := getUserIDFromCtx(ctx)
	if err != nil {
		return err
	}

	if err := w.difyClient.APIV1().Workspace().JoinMember(ctx, gen.WorkspaceMemberPayload{
		WorkspaceId:       req.WorkspaceID,
		AccountId:         acc.ID,
		Email:             req.Email,
		Role:              new(account.WorkspaceMemberRoleNormal.String()),
		OperatorAccountId: new(actorID),
	}); err != nil {
		return err
	}

	_, err = w.rbacMemberRole.ReplaceMemberRoles(ctx, req.WorkspaceID, actorID, acc.ID, []string{rbacRole})
	return err
}

type TransferOwnershipReq struct {
	WorkspaceID string
	FromOwnerID string // Dify account id of the expected current owner (optimistic guard)
	NewOwnerID  string // Dify account id of the new owner (an existing member)
}

// TransferOwnership moves ownership from the current owner to NewOwnerID across the
// core DB and the RBAC overlay as an all-or-nothing operation: if the RBAC step
// fails, the core swap is reverted and an error is returned, so a failed transfer
// leaves both systems unchanged and the caller can safely retry from a clean state.
// FromOwnerID is an optimistic guard — the request is rejected if it does not match
// the actual current owner, so a transfer built on a stale view of the owner fails
// instead of silently transferring from whoever the real owner turns out to be.
func (w *WorkspaceUsecase) TransferOwnership(ctx context.Context, req TransferOwnershipReq) error {
	if req.FromOwnerID == req.NewOwnerID {
		return errors.ErrorWorkspaceOwnerTransferSameMember
	}

	currentOwner, err := w.repo.GetTenantOwnerByTenantID(ctx, req.WorkspaceID)
	if err != nil {
		return err
	}
	if currentOwner == nil {
		return errors.ErrorWorkspaceNoCurrentOwner
	}
	if currentOwner.ID != req.FromOwnerID {
		return errors.ErrorWorkspaceOwnerTransferFromNotOwner
	}

	target, err := w.memberRepo.FindByID(ctx, req.NewOwnerID)
	if err != nil {
		if stderrors.Is(err, errors.ErrorMemberNotFound) {
			return errors.ErrorWorkspaceOwnerTransferTargetNotFound
		}
		return err
	}
	if target.Status != account.MemberStatusActive.String() {
		return errors.ErrorWorkspaceOwnerTransferTargetInactive
	}

	aiws, err := w.repo.FindByAccountID(ctx, target.ID)
	if err != nil {
		return err
	}
	isMember := false
	for _, v := range aiws {
		if v.TenantID == req.WorkspaceID {
			isMember = true
			break
		}
	}
	if !isMember {
		return errors.ErrorWorkspaceOwnerTransferTargetNotFound
	}

	var targetPrevRole string
	if err := data.WithTx(ctx, w.repo, func(ctx context.Context, txRepo workspace.OwnerRoleTransferRepo) error {
		var txErr error
		targetPrevRole, txErr = txRepo.TransferOwnerRole(ctx, workspace.TransferOwnerRoleParams{
			WorkspaceID: req.WorkspaceID,
			FromOwnerID: req.FromOwnerID,
			NewOwnerID:  target.ID,
		})
		return txErr
	}); err != nil {
		if stderrors.Is(err, workspace.ErrOwnerChanged) {
			return errors.ErrorWorkspaceOwnerTransferFromNotOwner
		}
		return err
	}

	revertCoreSwap := func(ctx context.Context) error {
		return data.WithTx(ctx, w.repo, func(ctx context.Context, txRepo workspace.OwnerRoleTransferRepo) error {
			_, e := txRepo.TransferOwnerRole(ctx, workspace.TransferOwnerRoleParams{
				WorkspaceID: req.WorkspaceID,
				FromOwnerID: target.ID,
				NewOwnerID:  req.FromOwnerID,
				FromNewRole: targetPrevRole,
			})
			return e
		})
	}
	if err := applyOwnerOverlay(ctx, ownerOverlay{
		client:       w.rbacOwner,
		logger:       w.logger,
		workspaceID:  req.WorkspaceID,
		fromOwnerID:  req.FromOwnerID,
		newOwnerID:   target.ID,
		revert:       revertCoreSwap,
		revertBudget: ownerRevertBudget(w.serverConf),
	}); err != nil {
		return err
	}
	return nil
}

// TryAddAccountToDefaultWorkspace tries to add the given account to the configured
// default workspace (if any). It does NOT switch the account's current workspace.
//
// Semantics:
// - If the account does not exist: returns errors.ErrorMemberNotFound
// - If no default workspace configured (or default workspace is invalid/archived): (\"\", false, nil)
// - If join succeeds (or already joined): (defaultWorkspaceID, true, nil)
func (w *WorkspaceUsecase) TryAddAccountToDefaultWorkspace(ctx context.Context, accountID string) (string, bool, error) {
	// Ensure the account exists (caller expects an error if not found).
	acc, err := w.memberRepo.FindByID(ctx, accountID)
	if err != nil {
		return "", false, err
	}

	defaultID, err := w.defaultWorkspace.GetDefaultWorkspaceID(ctx)
	if err != nil {
		return "", false, err
	}
	if defaultID == "" {
		return "", false, nil
	}

	// Validate workspace exists and is not archived.
	ws, err := w.repo.FindByID(ctx, defaultID)
	if err != nil {
		// Treat invalid default as \"not configured\" for this inner API.
		if data.IsNotFound(err) {
			return "", false, nil
		}
		return "", false, err
	}
	if ws.Status == workspace.WorkspaceStatusArchive.String() {
		return "", false, nil
	}

	err = w.difyClient.APIV1().Workspace().JoinMember(ctx, gen.WorkspaceMemberPayload{
		WorkspaceId: defaultID,
		AccountId:   accountID,
		Email:       acc.Email,
		Role:        new(account.WorkspaceMemberRoleNormal.String()),
		Current:     new(false),
	})
	if err != nil {
		return "", false, err
	}
	return defaultID, true, nil
}

func (uc *WorkspaceUsecase) ListWithoutPagination(ctx context.Context, op workspace.Selector) ([]*workspace.Workspace, error) {
	return uc.repo.ListWithoutPagination(ctx, op)
}

func (uc *WorkspaceUsecase) Run(ctx context.Context) error {
	// Sync on startup
	if err := uc.CheckNewWorkspaces(ctx, time.Now()); err != nil {
		uc.logger.Error("failed to sync all credentials to mq", "error", err)
	}

	// Start scheduler to periodically sync, cron per 5 minutes
	cronSchedule, err := scheduler.ParseCronString(uc.serverConf.Enterprise.WorkspaceSyncCron)
	if err != nil {
		return err
	}
	scheduler := &scheduler.Scheduler{
		Name:             "CheckNewWorkspaces",
		DifyRedis:        uc.difyRedis,
		Logger:           uc.logger,
		Schedule:         cronSchedule,
		OperationTimeout: uc.serverConf.Enterprise.WorkspaceSyncTimeout.AsDuration(),
		Processor:        uc.CheckNewWorkspaces,
	}
	if err := scheduler.Start(ctx); err != nil {
		uc.logger.Error("failed to start scheduler", "error", err)
	}

	return nil
}

func (uc *WorkspaceUsecase) CheckNewWorkspaces(ctx context.Context, _ time.Time) error {
	// if redis is empty, return time now
	createdAt, err := uc.difyRedis.Client().Get(ctx, "workspace:created_at").Int64()
	if err != nil || createdAt == 0 {
		createdAt = time.Now().Unix()
	}

	workspaces, err := uc.repo.GetWorkspacesByCreatedAt(ctx, time.Unix(createdAt, 0))
	if err != nil {
		return err
	}

	// find the latest workspace creation time
	latestWorkspaceCreationTime := time.Unix(0, 0)
	for _, workspace := range workspaces {
		if workspace.CreatedAt.After(latestWorkspaceCreationTime) {
			latestWorkspaceCreationTime = workspace.CreatedAt
		}
	}
	if latestWorkspaceCreationTime.IsZero() {
		latestWorkspaceCreationTime = time.Now()
	}
	// Queue credential sync tasks for all new workspaces
	for _, workspace := range workspaces {
		if err := credentialsync.QueueWorkspaceSyncTask(ctx, uc.difyRedis, workspace.ID, "scheduled_sync", uc.logger); err != nil {
			uc.logger.Warn("Failed to queue credential sync for workspace", "workspace_id", workspace.ID, "error", err)
		}
	}
	uc.difyRedis.Client().Set(ctx, "workspace:created_at", latestWorkspaceCreationTime.Unix(), 0)

	return nil

}

func (uc *WorkspaceUsecase) GetWorkspacePermission(ctx context.Context, workspaceID string) (*workspace.WorkspacePermission, error) {
	_, err := uc.repo.FindByID(ctx, workspaceID)
	if err != nil {
		return nil, errors.ErrorWorkspaceNotFound
	}

	permission, err := uc.permissionRepo.GetByWorkspaceID(ctx, workspaceID)
	if err != nil {
		if stderrors.Is(err, workspace.ErrorWorkspacePermissionNotFound) {
			return &workspace.WorkspacePermission{
				WorkspaceID: workspaceID,
				Permissions: workspace.DefaultWorkspacePermission,
			}, nil
		}
		return nil, err
	}
	return permission, nil
}

func (uc *WorkspaceUsecase) UpdateWorkspacePermission(ctx context.Context, workspaceID string, permissionData workspace.WorkspacePermissionData) (*workspace.WorkspacePermission, error) {
	_, err := uc.repo.FindByID(ctx, workspaceID)
	if err != nil {
		return nil, errors.ErrorWorkspaceNotFound
	}

	existing, err := uc.permissionRepo.GetByWorkspaceID(ctx, workspaceID)
	if err != nil {
		if stderrors.Is(err, workspace.ErrorWorkspacePermissionNotFound) {
			newPermission := &workspace.WorkspacePermission{
				WorkspaceID: workspaceID,
				Permissions: permissionData,
			}
			return uc.permissionRepo.Create(ctx, newPermission)
		}
		return nil, err
	}

	existing.Permissions = permissionData
	return uc.permissionRepo.Update(ctx, existing)
}
