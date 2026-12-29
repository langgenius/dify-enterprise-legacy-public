package biz

import (
	"context"
	stderrors "errors"
	"log/slog"
	"strings"

	"github.com/langgenius/dify-enterprise/pkg/account"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/membersync"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

type AdminWorkspaceMemberRepo interface {
	data.TransactionalRepository[AdminWorkspaceMemberRepo]
	FindByID(ctx context.Context, w *AdminWorkspaceMember) (*AdminWorkspaceMember, error)
	FindByWorkspaceIDAndMemberID(ctx context.Context, workspaceID string, memberID string) (*AdminWorkspaceMember, error)
	ListAll(ctx context.Context, op ListOption) (*AdminWorkspaceMemberList, error)
	UpdateRole(ctx context.Context, current *AdminWorkspaceMember, role string) (*AdminWorkspaceMember, error)
	TransferOwnership(ctx context.Context, workspaceID, fromMemberID, toMemberID, fromNewRole string) (*AdminWorkspaceOwnershipTransfer, error)
	Delete(ctx context.Context, w *AdminWorkspaceMember) error
	DeleteNonOwner(ctx context.Context, workspaceID, memberID string) error
	Add(ctx context.Context, w *AdminWorkspaceMember) (*AdminWorkspaceMember, error)
	DeleteByWorkspaceID(ctx context.Context, workspaceID string) error
	DeleteByMemberID(ctx context.Context, memberID string) error
	ListByWorkspaceID(ctx context.Context, workspaceID string) ([]*AdminWorkspaceMember, error)
	ListByMemberID(ctx context.Context, memberID string) ([]*AdminWorkspaceMember, error)
	CountMemberByWorkspaceID(ctx context.Context, workspaceID string) (int, error)
}

type AdminWorkspaceMember struct {
	WorkspaceID   string
	MemberID      string
	WorkspaceRole string
	JoinID        string
	RBACRoleID    string
	RBACRoleName  string
}

type AdminWorkspaceMemberList struct {
	Items []*AdminWorkspaceMember
	Total int32
}

type AdminWorkspaceOwnershipTransfer struct {
	PreviousOwner *AdminWorkspaceMember
	NewOwner      *AdminWorkspaceMember
}

type AdminWorkspaceMemberUsecase struct {
	workspaceMemberRepo AdminWorkspaceMemberRepo
	workspaceRepo       AdminWorkspaceRepo
	memberRepo          AdminMemberRepo
	rbacOwner           rbacclient.WorkspaceOwnerClient
	rbacMemberRole      rbacclient.MemberRoleClient
	logger              *slog.Logger
	difyClient          difyclient.DifyInterface
	difyRedis           *redisutil.DifyRedis
	serverConf          *conf.Server
}

func NewAdminWorkspaceMemberUsecase(repo AdminWorkspaceMemberRepo, workspaceRepo AdminWorkspaceRepo, memberRepo AdminMemberRepo, rbacOwner rbacclient.WorkspaceOwnerClient, rbacMemberRole rbacclient.MemberRoleClient, logger *slog.Logger, c *conf.Server, difyRedis *redisutil.DifyRedis) *AdminWorkspaceMemberUsecase {
	nlog := logger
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
	return &AdminWorkspaceMemberUsecase{
		workspaceMemberRepo: repo,
		workspaceRepo:       workspaceRepo,
		memberRepo:          memberRepo,
		rbacOwner:           rbacOwner,
		rbacMemberRole:      rbacMemberRole,
		logger:              nlog,
		difyClient:          clientset,
		difyRedis:           difyRedis,
		serverConf:          c,
	}
}

func (w *AdminWorkspaceMemberUsecase) isAnotherOwnerExists(ctx context.Context, workspaceID, memberID string) (bool, error) {
	members, err := w.workspaceMemberRepo.ListByWorkspaceID(ctx, workspaceID)
	if err != nil {
		return false, err
	}

	for _, member := range members {
		if member.WorkspaceRole == account.WorkspaceMemberRoleOwner.String() && member.MemberID != memberID {
			return true, nil
		}
	}
	return false, nil
}

func normalizeTransferFromRole(role string) (string, error) {
	if role == "" {
		return account.WorkspaceMemberRoleNormal.String(), nil
	}
	if !IsValidWorkspaceMemberRole(role) || role == account.WorkspaceMemberRoleOwner.String() {
		return "", errors.ErrorWorkspaceOwnerTransferInvalid
	}
	return role, nil
}

func (w *AdminWorkspaceMemberUsecase) List(ctx context.Context, op ListOption) (*AdminWorkspaceMemberList, error) {
	list, err := w.workspaceMemberRepo.ListAll(ctx, op)
	if err != nil {
		return nil, err
	}
	return list, nil
}

func (w *AdminWorkspaceMemberUsecase) Get(ctx context.Context, wid, mid string) (*AdminWorkspaceMember, error) {
	req := &AdminWorkspaceMember{
		WorkspaceID: wid,
		MemberID:    mid,
	}
	member, err := w.workspaceMemberRepo.FindByID(ctx, req)
	if err != nil {
		return nil, err
	}
	return member, nil
}

func (w *AdminWorkspaceMemberUsecase) Add(ctx context.Context, wid, mid, role string) (*AdminWorkspaceMember, error) {
	if !IsValidWorkspaceMemberRole(role) {
		return nil, errors.ErrorInvalidWorkspaceMemberRole
	}

	workspace, err := w.workspaceRepo.FindByID(ctx, wid)
	if err != nil {
		return nil, errors.ErrorWorkspaceNotFound
	}

	acc, err := w.memberRepo.FindByID(ctx, mid)
	if err != nil {
		return nil, errors.ErrorMemberNotFound
	}

	wid, mid = workspace.ID, acc.ID
	unlock, err := w.lockMemberRole(ctx, wid, mid)
	if err != nil {
		return nil, err
	}
	defer unlock()

	// Check if adding owner role and workspace already has an owner
	if role == account.WorkspaceMemberRoleOwner.String() {
		hasOwner, err := w.isAnotherOwnerExists(ctx, wid, mid)
		if err != nil {
			return nil, errors.NewInternalError("failed to check workspace owner: %v", err)
		}
		if hasOwner {
			return nil, errors.ErrorWorkspaceAlreadyHasOwner
		}
	}

	existingMember, err := w.workspaceMemberRepo.FindByWorkspaceIDAndMemberID(ctx, wid, mid)
	if err != nil && !stderrors.Is(err, errors.ErrorWorkspaceMemberNotFound) {
		return nil, errors.NewInternalError("failed to look up workspace member: %v", err)
	}
	if err == nil {
		// A normal membership can carry custom, restricted or multiple roles.
		// A retry of the same base role must never reset those bindings.
		if existingMember.WorkspaceRole == role {
			return existingMember, nil
		}
		if existingMember.WorkspaceRole == account.WorkspaceMemberRoleOwner.String() {
			return nil, errors.ErrorWorkspaceOwnerTransferRequired
		}
		// Preserve the legacy built-in upsert only when the binding still
		// matches the old base role. Other authorizations require explicit PUT.
		if !rbacclient.IsNil(w.rbacMemberRole) {
			bindings, err := w.rbacMemberRole.ListMemberRoles(ctx, wid, "", mid)
			if err != nil {
				return nil, errors.ErrorWorkspaceMemberBindingPending
			}
			if len(bindings) != 1 || bindings[0] == nil || !strings.EqualFold(bindings[0].RoleTag, existingMember.WorkspaceRole) {
				return nil, errors.ErrorWorkspaceMemberRoleConflict
			}
		}
		return w.updateBuiltinRole(ctx, existingMember, role)
	}

	req := &AdminWorkspaceMember{
		WorkspaceID:   wid,
		MemberID:      mid,
		WorkspaceRole: role,
	}

	if err := w.difyClient.APIV1().Workspace().JoinMember(ctx, gen.WorkspaceMemberPayload{
		WorkspaceId: wid,
		AccountId:   mid,
		Email:       acc.Email,
		Role:        new(role),
	}); err != nil {
		return nil, errors.NewInternalError("failed to add workspace member: %v", err)
	}
	if err := w.replaceRBACMemberRole(ctx, wid, mid, role); err != nil {
		return nil, err
	}
	return req, nil
}

func (w *AdminWorkspaceMemberUsecase) Update(ctx context.Context, wid, mid, role string) (*AdminWorkspaceMember, error) {
	if !IsValidWorkspaceMemberRole(role) {
		return nil, errors.ErrorInvalidWorkspaceMemberRole
	}
	unlock, err := w.lockMemberRole(ctx, wid, mid)
	if err != nil {
		return nil, err
	}
	defer unlock()
	existingMember, err := w.workspaceMemberRepo.FindByWorkspaceIDAndMemberID(ctx, wid, mid)
	if err != nil {
		return nil, err
	}

	// Owner changes must go through TransferWorkspaceOwnership to keep semantics explicit.
	if existingMember.WorkspaceRole == account.WorkspaceMemberRoleOwner.String() {
		if role == account.WorkspaceMemberRoleOwner.String() {
			if err := w.replaceRBACMemberRole(ctx, wid, mid, existingMember.WorkspaceRole); err != nil {
				return nil, err
			}
			return existingMember, nil
		}
		return nil, errors.ErrorWorkspaceOwnerTransferRequired
	}
	if role == account.WorkspaceMemberRoleOwner.String() {
		hasOwner, err := w.isAnotherOwnerExists(ctx, wid, mid)
		if err != nil {
			return nil, errors.NewInternalError("failed to check workspace owner: %v", err)
		}
		if hasOwner {
			return nil, errors.ErrorWorkspaceOwnerTransferRequired
		}
	}

	return w.updateBuiltinRole(ctx, existingMember, role)
}

func (w *AdminWorkspaceMemberUsecase) updateBuiltinRole(ctx context.Context, current *AdminWorkspaceMember, role string) (*AdminWorkspaceMember, error) {
	member, err := w.workspaceMemberRepo.UpdateRole(ctx, current, role)
	if err != nil {
		return nil, err
	}
	if err := w.replaceRBACMemberRole(ctx, member.WorkspaceID, member.MemberID, member.WorkspaceRole); err != nil {
		return nil, err
	}
	return member, nil
}

func (w *AdminWorkspaceMemberUsecase) replaceRBACMemberRole(ctx context.Context, workspaceID, memberID, workspaceRole string) error {
	if rbacclient.IsNil(w.rbacMemberRole) {
		return nil
	}

	roles, err := w.rbacMemberRole.ListRoles(ctx, workspaceID, "")
	if err != nil {
		return err
	}

	workspaceRole = strings.TrimSpace(workspaceRole)
	for _, role := range roles {
		if role == nil {
			continue
		}
		if strings.EqualFold(role.RoleTag, workspaceRole) {
			if role.Id == "" {
				return errors.ErrorInvalidWorkspaceMemberRole
			}
			_, err := w.rbacMemberRole.ReplaceMemberRoles(ctx, workspaceID, "", memberID, []string{role.Id})
			return err
		}
	}
	return errors.ErrorInvalidWorkspaceMemberRole
}

func (w *AdminWorkspaceMemberUsecase) TransferOwnership(ctx context.Context, wid, fromMemberID, toMemberID, fromNewRole string) (*AdminWorkspaceOwnershipTransfer, error) {
	if fromMemberID == toMemberID {
		return nil, errors.ErrorWorkspaceOwnerTransferSameMember
	}
	normalizedFromRole, err := normalizeTransferFromRole(fromNewRole)
	if err != nil {
		return nil, err
	}

	if _, err = w.workspaceRepo.FindByID(ctx, wid); err != nil {
		return nil, errors.ErrorWorkspaceNotFound
	}

	fromMember, err := w.workspaceMemberRepo.FindByWorkspaceIDAndMemberID(ctx, wid, fromMemberID)
	if err != nil {
		return nil, errors.ErrorWorkspaceOwnerTransferFromNotOwner
	}

	toMember, err := w.workspaceMemberRepo.FindByWorkspaceIDAndMemberID(ctx, wid, toMemberID)
	if err != nil {
		return nil, errors.ErrorWorkspaceOwnerTransferTargetNotFound
	}

	toAccount, err := w.memberRepo.FindByID(ctx, toMemberID)
	if err != nil {
		return nil, errors.ErrorMemberNotFound
	}
	if toAccount.Status != account.MemberStatusActive.String() {
		return nil, errors.ErrorWorkspaceOwnerTransferTargetInactive
	}

	if toMember.WorkspaceRole == account.WorkspaceMemberRoleOwner.String() {
		reconciled, err := w.reconcileRBACOwner(ctx, wid, fromMemberID, toMemberID)
		if err != nil {
			return nil, err
		}
		previousOwner := toMember
		if reconciled {
			previousOwner = fromMember
		}
		return &AdminWorkspaceOwnershipTransfer{
			PreviousOwner: previousOwner,
			NewOwner:      toMember,
		}, nil
	}
	if fromMember.WorkspaceRole != account.WorkspaceMemberRoleOwner.String() {
		return nil, errors.ErrorWorkspaceOwnerTransferFromNotOwner
	}

	var transfer *AdminWorkspaceOwnershipTransfer
	err = data.WithTx(ctx, w.workspaceMemberRepo, func(ctx context.Context, txRepo AdminWorkspaceMemberRepo) error {
		var txErr error
		transfer, txErr = txRepo.TransferOwnership(ctx, wid, fromMemberID, toMemberID, normalizedFromRole)
		return txErr
	})
	if err != nil {
		if errors.ErrorWorkspaceOwnerTransferInvalid.Is(err) || errors.ErrorWorkspaceOwnerTransferFromNotOwner.Is(err) {
			return nil, err
		}
		return nil, errors.NewInternalError("failed to transfer workspace ownership: %v", err)
	}

	revertCoreSwap := func(ctx context.Context) error {
		return data.WithTx(ctx, w.workspaceMemberRepo, func(ctx context.Context, txRepo AdminWorkspaceMemberRepo) error {
			_, e := txRepo.TransferOwnership(ctx, wid, toMemberID, fromMemberID, toMember.WorkspaceRole)
			return e
		})
	}
	if err := applyOwnerOverlay(ctx, ownerOverlay{
		client:       w.rbacOwner,
		logger:       w.logger,
		workspaceID:  wid,
		fromOwnerID:  fromMemberID,
		newOwnerID:   toMemberID,
		revert:       revertCoreSwap,
		revertBudget: ownerRevertBudget(w.serverConf),
	}); err != nil {
		return nil, err
	}
	return transfer, nil
}

func (w *AdminWorkspaceMemberUsecase) reconcileRBACOwner(ctx context.Context, wid, fromMemberID, toMemberID string) (bool, error) {
	if !rbacOverlayActive(w.rbacOwner) {
		return false, nil
	}
	stale, err := w.rbacOwner.IsWorkspaceOwner(ctx, wid, fromMemberID)
	if err != nil {
		return false, err
	}
	if !stale {
		return false, nil
	}
	if err := syncOwnerOverlay(ctx, w.rbacOwner, wid, fromMemberID, toMemberID); err != nil {
		return false, err
	}
	return true, nil
}

func (w *AdminWorkspaceMemberUsecase) Delete(ctx context.Context, wid, mid string) error {
	if err := w.workspaceMemberRepo.DeleteNonOwner(ctx, wid, mid); err != nil {
		if errors.ErrorCannotDeleteWorkspaceOwner.Is(err) {
			return err
		}
		if errors.ErrorInvalidID.Is(err) {
			return errors.ErrorWorkspaceMemberNotFound
		}
		return errors.NewInternalError("failed to delete workspace member: %v", err)
	}

	if err := membersync.QueueMemberSyncTask(ctx, w.difyRedis, wid, mid, "admin_api_workspace_member_delete", w.logger); err != nil {
		w.logger.Warn("Failed to queue member sync task", "workspace_id", wid, "member_id", mid, "error", err)
	}

	return nil
}
