package data

import (
	"context"
	"time"

	"log/slog"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenantaccountjoin"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

type adminWorkspaceMemberRepo struct {
	data   *Data
	logger *slog.Logger
	tx     *dify_ent.Tx
}

func NewAdminWorkspaceMemberRepo(data *Data, logger *slog.Logger) biz.AdminWorkspaceMemberRepo {
	return &adminWorkspaceMemberRepo{
		data:   data,
		logger: logger,
	}
}

func (a *adminWorkspaceMemberRepo) Begin(ctx context.Context) (data.TransactionalRepository[biz.AdminWorkspaceMemberRepo], error) {
	tx, err := a.data.difyClient.Tx(ctx)
	if err != nil {
		return nil, err
	}
	return &adminWorkspaceMemberRepo{
		data:   a.data,
		logger: a.logger,
		tx:     tx,
	}, nil
}

func (a *adminWorkspaceMemberRepo) GetTx() data.Transaction {
	return a.tx
}

func (a *adminWorkspaceMemberRepo) Unwrap() biz.AdminWorkspaceMemberRepo {
	return a
}

func (a *adminWorkspaceMemberRepo) client() *dify_ent.Client {
	if a.tx != nil {
		return a.tx.Client()
	}
	return a.data.difyClient
}

func (a *adminWorkspaceMemberRepo) FindByID(ctx context.Context, m *biz.AdminWorkspaceMember) (*biz.AdminWorkspaceMember, error) {
	tid, err := uuid.Parse(m.WorkspaceID)
	if err != nil {
		return nil, err
	}
	aid, err := uuid.Parse(m.MemberID)
	if err != nil {
		return nil, err
	}
	record, err := a.client().TenantAccountJoin.Query().
		Where(tenantaccountjoin.TenantID(tid), tenantaccountjoin.AccountID(aid)).
		First(ctx)
	if data.IsNotFound(err) {
		return nil, errors.ErrorWorkspaceMemberNotFound
	}
	if err != nil {
		return nil, err
	}
	return &biz.AdminWorkspaceMember{
		WorkspaceID:   record.TenantID.String(),
		MemberID:      record.AccountID.String(),
		WorkspaceRole: record.Role,
	}, nil
}

func (a *adminWorkspaceMemberRepo) FindByWorkspaceIDAndMemberID(ctx context.Context, workspaceID string, memberID string) (*biz.AdminWorkspaceMember, error) {
	tid, err := uuid.Parse(workspaceID)
	if err != nil {
		return nil, err
	}
	aid, err := uuid.Parse(memberID)
	if err != nil {
		return nil, err
	}
	record, err := a.client().TenantAccountJoin.Query().
		Where(tenantaccountjoin.TenantID(tid), tenantaccountjoin.AccountID(aid)).
		First(ctx)
	if data.IsNotFound(err) {
		return nil, errors.ErrorWorkspaceMemberNotFound
	}
	if err != nil {
		return nil, err
	}
	return &biz.AdminWorkspaceMember{
		WorkspaceID:   record.TenantID.String(),
		MemberID:      record.AccountID.String(),
		WorkspaceRole: record.Role,
		JoinID:        record.ID.String(),
	}, nil
}

func (a *adminWorkspaceMemberRepo) ListAll(ctx context.Context, op biz.ListOption) (*biz.AdminWorkspaceMemberList, error) {
	limit := op.ResultPerPage
	page := op.PageNumber
	offset := pagination.CalcOffset(page, limit)
	query := a.client().TenantAccountJoin.Query()
	selector := op.Selector
	if selector != nil {
		if selector.WorkspaceID != "" {
			tid, err := uuid.Parse(selector.WorkspaceID)
			if err != nil {
				return nil, err
			}
			query = query.Where(tenantaccountjoin.TenantID(tid))
		}
		if selector.Role != "" {
			query = query.Where(tenantaccountjoin.RoleEQ(selector.Role))
		}
	}
	total, err := query.Count(ctx)
	if err != nil {
		return nil, err
	}
	records, err := query.Order(dify_ent.Asc(tenantaccountjoin.FieldCreatedAt), dify_ent.Asc(tenantaccountjoin.FieldID)).
		Offset(offset).
		Limit(int(limit)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	list := &biz.AdminWorkspaceMemberList{
		Total: int32(total),
	}
	for _, r := range records {
		member := &biz.AdminWorkspaceMember{
			WorkspaceID:   r.TenantID.String(),
			MemberID:      r.AccountID.String(),
			WorkspaceRole: r.Role,
		}
		list.Items = append(list.Items, member)
	}
	return list, nil
}

func (a *adminWorkspaceMemberRepo) ListByWorkspaceID(ctx context.Context, workspaceID string) ([]*biz.AdminWorkspaceMember, error) {
	tid, err := uuid.Parse(workspaceID)
	if err != nil {
		return nil, err
	}

	records, err := a.client().TenantAccountJoin.Query().
		Where(tenantaccountjoin.TenantID(tid)).
		Order(dify_ent.Asc(tenantaccountjoin.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, err
	}

	var members []*biz.AdminWorkspaceMember
	for _, r := range records {
		member := &biz.AdminWorkspaceMember{
			WorkspaceID:   r.TenantID.String(),
			MemberID:      r.AccountID.String(),
			WorkspaceRole: r.Role,
		}
		members = append(members, member)
	}
	return members, nil
}

// UpdateRole only changes the membership that was checked by the caller.
// A concurrent transfer or delete/rejoin must not demote a new owner.
func (a *adminWorkspaceMemberRepo) UpdateRole(ctx context.Context, current *biz.AdminWorkspaceMember, role string) (*biz.AdminWorkspaceMember, error) {
	tid, err := uuid.Parse(current.WorkspaceID)
	if err != nil {
		return nil, err
	}
	aid, err := uuid.Parse(current.MemberID)
	if err != nil {
		return nil, err
	}
	joinID, err := uuid.Parse(current.JoinID)
	if err != nil {
		return nil, errors.ErrorInvalidID
	}
	updated, err := a.client().TenantAccountJoin.UpdateOneID(joinID).
		Where(tenantaccountjoin.TenantID(tid), tenantaccountjoin.AccountID(aid), tenantaccountjoin.Role(current.WorkspaceRole)).
		SetRole(role).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	if data.IsNotFound(err) {
		return nil, errors.ErrorWorkspaceMemberRoleConflict
	}
	if err != nil {
		return nil, err
	}
	return &biz.AdminWorkspaceMember{
		WorkspaceID:   updated.TenantID.String(),
		MemberID:      updated.AccountID.String(),
		WorkspaceRole: updated.Role,
		JoinID:        updated.ID.String(),
	}, nil
}

func (a *adminWorkspaceMemberRepo) TransferOwnership(
	ctx context.Context,
	workspaceID,
	fromMemberID,
	toMemberID,
	fromNewRole string,
) (*biz.AdminWorkspaceOwnershipTransfer, error) {
	tid, err := uuid.Parse(workspaceID)
	if err != nil {
		return nil, errors.ErrorWorkspaceOwnerTransferInvalid
	}
	fromID, err := uuid.Parse(fromMemberID)
	if err != nil {
		return nil, errors.ErrorWorkspaceOwnerTransferInvalid
	}
	toID, err := uuid.Parse(toMemberID)
	if err != nil {
		return nil, errors.ErrorWorkspaceOwnerTransferInvalid
	}

	client := a.client()
	fromJoin, err := client.TenantAccountJoin.Query().
		Where(tenantaccountjoin.TenantID(tid), tenantaccountjoin.AccountID(fromID)).
		First(ctx)
	if data.IsNotFound(err) {
		return nil, errors.ErrorWorkspaceOwnerTransferInvalid
	}
	if err != nil {
		return nil, err
	}
	if fromJoin.Role != account.WorkspaceMemberRoleOwner.String() {
		return nil, errors.ErrorWorkspaceOwnerTransferInvalid
	}

	toJoin, err := client.TenantAccountJoin.Query().
		Where(tenantaccountjoin.TenantID(tid), tenantaccountjoin.AccountID(toID)).
		First(ctx)
	if data.IsNotFound(err) {
		return nil, errors.ErrorWorkspaceOwnerTransferInvalid
	}
	if err != nil {
		return nil, err
	}

	demoted, err := client.TenantAccountJoin.Update().
		Where(
			tenantaccountjoin.TenantID(tid),
			tenantaccountjoin.AccountID(fromID),
			tenantaccountjoin.Role(account.WorkspaceMemberRoleOwner.String()),
		).
		SetRole(fromNewRole).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	if err != nil {
		return nil, err
	}
	if demoted == 0 {
		return nil, errors.ErrorWorkspaceOwnerTransferFromNotOwner
	}
	if demoted > 1 {
		a.logger.Error("workspace ownership transfer: multiple owner rows for one member",
			"workspace_id", tid.String(), "from_member_id", fromID.String(), "rows_demoted", demoted)
		return nil, errors.NewInternalError("owner transfer demoted %d rows for member %s in workspace %s", demoted, fromID, tid)
	}

	updatedToJoin, err := client.TenantAccountJoin.UpdateOneID(toJoin.ID).
		SetRole(account.WorkspaceMemberRoleOwner.String()).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	if err != nil {
		return nil, err
	}

	return &biz.AdminWorkspaceOwnershipTransfer{
		PreviousOwner: &biz.AdminWorkspaceMember{
			WorkspaceID:   tid.String(),
			MemberID:      fromID.String(),
			WorkspaceRole: fromNewRole,
		},
		NewOwner: &biz.AdminWorkspaceMember{
			WorkspaceID:   updatedToJoin.TenantID.String(),
			MemberID:      updatedToJoin.AccountID.String(),
			WorkspaceRole: updatedToJoin.Role,
		},
	}, nil
}

func (a *adminWorkspaceMemberRepo) Delete(ctx context.Context, m *biz.AdminWorkspaceMember) error {
	tid, err := uuid.Parse(m.WorkspaceID)
	if err != nil {
		return err
	}
	aid, err := uuid.Parse(m.MemberID)
	if err != nil {
		return err
	}
	query := a.client().TenantAccountJoin.Delete().
		Where(tenantaccountjoin.TenantID(tid), tenantaccountjoin.AccountID(aid))
	if m.JoinID != "" {
		joinID, err := uuid.Parse(m.JoinID)
		if err != nil {
			return errors.ErrorInvalidID
		}
		query.Where(tenantaccountjoin.ID(joinID), tenantaccountjoin.Role(m.WorkspaceRole))
	}
	_, err = query.Exec(ctx)
	return err
}

func (a *adminWorkspaceMemberRepo) DeleteNonOwner(ctx context.Context, workspaceID, memberID string) error {
	tid, err := uuid.Parse(workspaceID)
	if err != nil {
		return errors.ErrorInvalidID
	}
	aid, err := uuid.Parse(memberID)
	if err != nil {
		return errors.ErrorInvalidID
	}
	count, err := a.client().TenantAccountJoin.Delete().
		Where(
			tenantaccountjoin.TenantID(tid),
			tenantaccountjoin.AccountID(aid),
			tenantaccountjoin.RoleNEQ(account.WorkspaceMemberRoleOwner.String()),
		).
		Exec(ctx)
	if err != nil {
		return err
	}
	if count == 0 {
		return errors.ErrorCannotDeleteWorkspaceOwner
	}
	return nil
}

func (a *adminWorkspaceMemberRepo) Add(ctx context.Context, m *biz.AdminWorkspaceMember) (*biz.AdminWorkspaceMember, error) {
	tid, err := uuid.Parse(m.WorkspaceID)
	if err != nil {
		return nil, err
	}
	aid, err := uuid.Parse(m.MemberID)
	if err != nil {
		return nil, err
	}

	exist, err := a.client().TenantAccountJoin.Query().
		Where(tenantaccountjoin.TenantID(tid), tenantaccountjoin.AccountID(aid)).
		Exist(ctx)
	if err != nil {
		return nil, err
	}
	if exist {
		return nil, errors.ErrorWorkspaceMemberAlreadyExists
	}
	create := a.client().TenantAccountJoin.Create().
		SetTenantID(tid).
		SetAccountID(aid).
		SetRole(m.WorkspaceRole).
		SetCreatedAt(time.Now().UTC()).
		SetUpdatedAt(time.Now().UTC()).
		SetInvitedBy(uuid.Nil)
	if m.JoinID != "" {
		joinID, err := uuid.Parse(m.JoinID)
		if err != nil {
			return nil, errors.ErrorInvalidID
		}
		create.SetID(joinID)
	}
	record, err := create.Save(ctx)
	if dify_ent.IsConstraintError(err) {
		return nil, errors.ErrorWorkspaceMemberAlreadyExists
	}
	if err != nil {
		return nil, err
	}
	return &biz.AdminWorkspaceMember{
		WorkspaceID:   record.TenantID.String(),
		MemberID:      record.AccountID.String(),
		WorkspaceRole: record.Role,
		JoinID:        record.ID.String(),
	}, nil
}

func (a *adminWorkspaceMemberRepo) DeleteByWorkspaceID(ctx context.Context, workspaceID string) error {
	tid, err := uuid.Parse(workspaceID)
	if err != nil {
		return err
	}
	_, err = a.client().TenantAccountJoin.Delete().
		Where(tenantaccountjoin.TenantID(tid)).
		Exec(ctx)
	return err
}

func (a *adminWorkspaceMemberRepo) DeleteByMemberID(ctx context.Context, memberID string) error {
	aid, err := uuid.Parse(memberID)
	if err != nil {
		return errors.ErrorInvalidID
	}
	_, err = a.client().TenantAccountJoin.Delete().
		Where(tenantaccountjoin.AccountID(aid)).
		Exec(ctx)
	return err
}

func (a *adminWorkspaceMemberRepo) ListByMemberID(ctx context.Context, memberID string) ([]*biz.AdminWorkspaceMember, error) {
	aid, err := uuid.Parse(memberID)
	if err != nil {
		return nil, errors.ErrorInvalidID
	}

	records, err := a.client().TenantAccountJoin.Query().
		Where(tenantaccountjoin.AccountID(aid)).
		Order(dify_ent.Asc(tenantaccountjoin.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, err
	}

	var members []*biz.AdminWorkspaceMember
	for _, r := range records {
		member := &biz.AdminWorkspaceMember{
			WorkspaceID:   r.TenantID.String(),
			MemberID:      r.AccountID.String(),
			WorkspaceRole: r.Role,
		}
		members = append(members, member)
	}
	return members, nil
}

func (a *adminWorkspaceMemberRepo) CountMemberByWorkspaceID(ctx context.Context, workspaceID string) (int, error) {
	tid, err := uuid.Parse(workspaceID)
	if err != nil {
		return 0, err
	}
	return a.client().TenantAccountJoin.Query().
		Where(tenantaccountjoin.TenantID(tid)).
		Count(ctx)
}
