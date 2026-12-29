package data

import (
	"context"
	"time"

	"log/slog"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenant"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenantaccountjoin"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/pkg/errors"
)

type adminWorkspaceRepo struct {
	data   *Data
	logger *slog.Logger
}

func NewAdminWorkspaceRepo(data *Data, logger *slog.Logger) biz.AdminWorkspaceRepo {
	return &adminWorkspaceRepo{
		data:   data,
		logger: logger,
	}
}

func (a *adminWorkspaceRepo) convertTenantToBiz(t *dify_ent.Tenant) *biz.AdminWorkspace {
	return &biz.AdminWorkspace{
		ID:               t.ID.String(),
		Name:             t.Name,
		Status:           t.Status,
		CreatedAt:        t.CreatedAt,
		UpdatedAt:        t.UpdatedAt,
		EncryptPublicKey: t.EncryptPublicKey,
	}
}

func (a *adminWorkspaceRepo) FindByName(ctx context.Context, name string) (*biz.AdminWorkspace, error) {
	ws, err := a.data.difyClient.Tenant.Query().Where(tenant.Name(name)).First(ctx)
	if data.IsNotFound(err) {
		return nil, errors2.ErrorWorkspaceNotFound
	}
	if err != nil {
		return nil, err
	}
	return a.convertTenantToBiz(ws), nil
}

func (a *adminWorkspaceRepo) FindByID(ctx context.Context, id string) (*biz.AdminWorkspace, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}
	ws, err := a.data.difyClient.Tenant.Query().Where(tenant.ID(uid)).First(ctx)
	if err != nil {
		return nil, err
	}

	workspace := a.convertTenantToBiz(ws)

	owner, err := a.data.difyClient.TenantAccountJoin.Query().
		Where(
			tenantaccountjoin.TenantID(uid),
			tenantaccountjoin.Role(account.WorkspaceMemberRoleOwner.String()),
		).
		WithAccount().
		First(ctx)
	if err == nil && owner.Edges.Account != nil {
		workspace.OwnerID = owner.AccountID.String()
		workspace.OwnerEmail = owner.Edges.Account.Email
		workspace.OwnerName = owner.Edges.Account.Name
	}

	return workspace, nil
}

func (a *adminWorkspaceRepo) ListAll(ctx context.Context, op biz.ListOption) ([]*biz.AdminWorkspace, int32, error) {
	query := a.data.difyClient.Tenant.Query()
	var selector *biz.Selector = op.Selector

	if selector != nil {
		if selector.Name != "" {
			query = query.Where(tenant.NameContains(selector.Name))
		}
		if selector.Status != "" {
			query = query.Where(tenant.StatusEQ(selector.Status))
		}
	}
	order := dify_ent.Desc(tenant.FieldCreatedAt)
	total, err := query.Count(ctx)
	if err != nil {
		return nil, 0, errors.Wrap(errors2.ErrorDatabase, err.Error())
	}

	offset := pagination.CalcOffset(op.PageNumber, op.ResultPerPage)
	items, err := query.
		Offset(offset).
		Order(order).
		Limit(int(op.ResultPerPage)).
		All(ctx)
	if err != nil {
		return nil, 0, err
	}

	result := make([]*biz.AdminWorkspace, len(items))
	for i, item := range items {
		workspace := a.convertTenantToBiz(item)

		owner, err := a.data.difyClient.TenantAccountJoin.Query().
			Where(
				tenantaccountjoin.TenantID(item.ID),
				tenantaccountjoin.Role(account.WorkspaceMemberRoleOwner.String()),
			).
			WithAccount().
			First(ctx)
		if err == nil && owner.Edges.Account != nil {
			workspace.OwnerID = owner.AccountID.String()
			workspace.OwnerEmail = owner.Edges.Account.Email
			workspace.OwnerName = owner.Edges.Account.Name
		}

		result[i] = workspace
	}
	return result, int32(total), nil
}

// func (a *adminWorkspaceRepo) ListFilter(ctx context.Context, filter *biz.SCIMFilter, startIndex, count int) ([]*biz.AdminWorkspace, int, error) {
// 	query := a.data.difyClient.Tenant.Query()
// 	if filter != nil {
// 		query = a.applyWorkspaceFilter(query, filter)
// 	}
//
// 	total, err := query.Count(ctx)
// 	if err != nil {
// 		return nil, 0, err
// 	}
//
// 	if startIndex > 0 {
// 		startIndex-- // startIndex is 1-based
// 	}
// 	order := ent.Asc(tenant.FieldCreatedAt)
// 	query = query.Offset(startIndex).Limit(count).Order(order)
//
// 	tenants, err := query.All(ctx)
// 	if err != nil {
// 		return nil, 0, err
// 	}
// 	workspaces := make([]*biz.AdminWorkspace, 0, len(tenants))
// 	for _, t := range tenants {
// 		workspaces = append(workspaces, &biz.AdminWorkspace{
// 			ID:        t.ID.String(),
// 			Name:      t.Name,
// 			Status:    t.Status,
// 			CreatedAt: t.CreatedAt,
// 			UpdatedAt: t.UpdatedAt,
// 		})
// 	}
//
// 	return workspaces, total, nil
//
// }
//
// func (a *adminWorkspaceRepo) applyWorkspaceFilter(query *ent.TenantQuery, filter *biz.SCIMFilter) *ent.TenantQuery {
// 	if filter == nil {
// 		return query
// 	}
//
// 	switch filter.Attribute {
// 	case "displayName":
// 		if strValue, ok := filter.Value.(string); ok {
// 			switch filter.Operator {
// 			case "eq":
// 				return query.Where(tenant.NameEQ(strValue))
// 			case "co":
// 				return query.Where(tenant.NameContains(strValue))
// 			case "sw":
// 				return query.Where(tenant.NameHasPrefix(strValue))
// 			case "ew":
// 				return query.Where(tenant.NameHasSuffix(strValue))
// 			}
// 		}
// 	case "status":
// 		if strValue, ok := filter.Value.(string); ok {
// 			if filter.Operator == "eq" {
// 				return query.Where(tenant.StatusEQ(strValue))
// 			}
// 		}
// 	case "plan":
// 		if strValue, ok := filter.Value.(string); ok {
// 			if filter.Operator == "eq" {
// 				return query.Where(tenant.PlanEQ(strValue))
// 			}
// 		}
// 	}
//
// 	return query
// }

func (a *adminWorkspaceRepo) Update(ctx context.Context, w *biz.AdminWorkspace) (*biz.AdminWorkspace, error) {
	uid, err := uuid.Parse(w.ID)
	if err != nil {
		return nil, errors.Wrap(errors2.ErrorInvalidID, err.Error())
	}
	ws, err := a.data.difyClient.Tenant.UpdateOneID(uid).
		SetName(w.Name).
		SetStatus(w.Status).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	if err != nil {
		return nil, err
	}
	return a.convertTenantToBiz(ws), nil
}

func (a *adminWorkspaceRepo) Delete(ctx context.Context, id string) error {
	wid, err := uuid.Parse(id)
	if err != nil {
		return errors.Wrap(errors2.ErrorDatabase, err.Error())
	}

	if _, err = a.data.difyClient.Tenant.Delete().Where(tenant.ID(wid)).Exec(ctx); err != nil {
		return err
	}

	if _, err = a.data.difyClient.TenantAccountJoin.Delete().Where(tenantaccountjoin.TenantID(wid)).Exec(ctx); err != nil {
		return err
	}
	return nil
}

func (a *adminWorkspaceRepo) CountAll(ctx context.Context) (int, error) {
	return a.data.difyClient.Tenant.Query().Count(ctx)
}
