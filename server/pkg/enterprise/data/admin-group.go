package data

import (
	"context"
	"errors"
	"fmt"

	"log/slog"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroup"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroupclosure"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroupjoin"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

type adminGroupRepo struct {
	data   *Data
	logger *slog.Logger
}

func (a adminGroupRepo) GetMaxOrderIndex(ctx context.Context) (int, error) {
	maxOrder, err := a.data.enterpriseClient.MemberGroup.Query().
		Order(enterprise_ent.Desc(membergroup.FieldSortOrder)).
		First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return -1, nil
		}
		return -1, err
	}
	return maxOrder.SortOrder, nil
}

func (a adminGroupRepo) Create(ctx context.Context, name string) (*biz.AdminGroup, error) {
	tx, err := a.data.enterpriseClient.Tx(ctx)
	if err != nil {
		return nil, err
	}
	rollback := func(tx *enterprise_ent.Tx, err error) error {
		if rerr := tx.Rollback(); rerr != nil {
			if errors.Is(err, errors2.ErrorAdminGroupAlreadyExists) {
				return err
			}
			err = fmt.Errorf("%w: %w", err, rerr)
		}
		return err
	}

	exists, err := tx.MemberGroup.Query().
		Where(membergroup.NameEQ(name)).
		Exist(ctx)
	if err != nil {
		return nil, rollback(tx, err)
	}
	if exists {
		a.logger.Info("member group already exists", "name", name)
		return nil, rollback(tx, errors2.ErrorAdminGroupAlreadyExists)
	}

	// Get max order within transaction
	maxOrder, err := tx.MemberGroup.Query().
		Order(enterprise_ent.Desc(membergroup.FieldSortOrder)).
		First(ctx)

	var nextOrder int
	if err != nil {
		if data.IsNotFound(err) {
			nextOrder = 0 // if no groups exist, start from 0
		} else {
			return nil, rollback(tx, err)
		}
	} else {
		nextOrder = maxOrder.SortOrder + 1
	}

	group, err := tx.MemberGroup.Create().
		SetName(name).
		SetSortOrder(nextOrder).
		Save(ctx)

	if err != nil {
		return nil, rollback(tx, err)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return &biz.AdminGroup{
		ID:        group.ID.String(),
		Name:      group.Name,
		CreatedAt: group.CreatedAt,
		UpdatedAt: group.UpdatedAt,
	}, nil
}

func (a adminGroupRepo) FindByID(ctx context.Context, id string) (*biz.AdminGroup, error) {
	gid, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}
	group, err := a.data.enterpriseClient.MemberGroup.Query().Where(
		membergroup.ID(gid)).First(ctx)

	if err != nil {
		return nil, err
	}

	return &biz.AdminGroup{
		ID:        group.ID.String(),
		Name:      group.Name,
		CreatedAt: group.CreatedAt,
		UpdatedAt: group.UpdatedAt,
	}, nil
}

func (a adminGroupRepo) FindByName(ctx context.Context, name string) (*biz.AdminGroup, error) {
	g, err := a.data.enterpriseClient.MemberGroup.Query().Where(membergroup.NameEQ(name)).First(ctx)
	switch {
	case data.IsNotFound(err):
		return nil, errors2.ErrorAdminGroupNotFound
	case err != nil:
		return nil, err
	}
	return &biz.AdminGroup{
		ID:        g.ID.String(),
		Name:      g.Name,
		CreatedAt: g.CreatedAt,
		UpdatedAt: g.UpdatedAt,
	}, nil
}

func (a adminGroupRepo) ExistsByName(ctx context.Context, name string) (bool, error) {
	return a.data.enterpriseClient.MemberGroup.Query().Where(membergroup.NameEQ(name)).Exist(ctx)
}

func (a adminGroupRepo) ExistsByID(ctx context.Context, id string) (bool, error) {
	gid, err := uuid.Parse(id)
	if err != nil {
		return false, err
	}
	return a.data.enterpriseClient.MemberGroup.Query().Where(membergroup.ID(gid)).Exist(ctx)
}

func (a adminGroupRepo) ListAll(ctx context.Context, op biz.ListOption) ([]*biz.AdminGroup, int, error) {
	query := a.data.enterpriseClient.MemberGroup.Query()
	selector := op.Selector
	if selector != nil && selector.Name != "" {
		query = query.Where(membergroup.NameContains(selector.Name))
	}
	order := enterprise_ent.Desc(membergroup.FieldCreatedAt)
	total, err := query.Count(ctx)
	if err != nil {
		return nil, 0, err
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
	result := make([]*biz.AdminGroup, 0, len(items))
	for _, item := range items {
		result = append(result, &biz.AdminGroup{
			ID:        item.ID.String(),
			Name:      item.Name,
			CreatedAt: item.CreatedAt,
			UpdatedAt: item.UpdatedAt,
		})
	}
	return result, total, nil
}

func (a adminGroupRepo) ListFilter(ctx context.Context, selector []predicate.MemberGroup, startIndex, count int) ([]*biz.AdminGroup, int, error) {
	limit := count
	if limit <= 0 {
		limit = 10
	}
	offset := max(startIndex-1, 0)
	order := enterprise_ent.Desc(membergroup.FieldCreatedAt)

	total, err := a.data.enterpriseClient.MemberGroup.Query().
		Where(selector...).
		Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	groups, err := a.data.enterpriseClient.MemberGroup.Query().
		Where(selector...).
		Order(order).
		Offset(offset).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, 0, err
	}
	res := make([]*biz.AdminGroup, 0, len(groups))
	for _, group := range groups {
		res = append(res, &biz.AdminGroup{
			ID:        group.ID.String(),
			Name:      group.Name,
			CreatedAt: group.CreatedAt,
			UpdatedAt: group.UpdatedAt,
		})
	}
	return res, total, nil
}

func (a adminGroupRepo) Update(ctx context.Context, g *biz.AdminGroup) (*biz.AdminGroup, error) {
	gid, err := uuid.Parse(g.ID)
	if err != nil {
		return nil, err
	}
	group, err := a.data.enterpriseClient.MemberGroup.UpdateOneID(gid).
		Where(membergroup.ID(gid)).
		SetName(g.Name).
		Save(ctx)
	if err != nil {
		return nil, err
	}
	return &biz.AdminGroup{
		ID:        group.ID.String(),
		Name:      group.Name,
		CreatedAt: group.CreatedAt,
		UpdatedAt: group.UpdatedAt,
	}, nil
}

func (a adminGroupRepo) Delete(ctx context.Context, id string) error {
	gid, err := uuid.Parse(id)
	if err != nil {
		return err
	}

	// Use a transaction to ensure atomicity of the cascade delete
	tx, err := a.data.enterpriseClient.Tx(ctx)
	if err != nil {
		return err
	}

	rollback := func(tx *enterprise_ent.Tx, err error) error {
		if rerr := tx.Rollback(); rerr != nil {
			err = fmt.Errorf("%w: %w", err, rerr)
		}
		return err
	}

	// Check if the group exists before attempting deletion
	exists, err := tx.MemberGroup.Query().Where(membergroup.ID(gid)).Exist(ctx)
	if err != nil {
		return rollback(tx, err)
	}
	if !exists {
		return rollback(tx, errors2.ErrorAdminGroupNotFound)
	}

	// 1. Delete all members associated with the group (MemberGroupJoin)
	if _, err := tx.MemberGroupJoin.Delete().
		Where(membergroupjoin.MemberGroupIDEQ(gid)).
		Exec(ctx); err != nil {
		return rollback(tx, err)
	}

	// 2. Delete closure records where this group is an ancestor
	if _, err := tx.MemberGroupClosure.Delete().
		Where(membergroupclosure.AncestorGroupIDEQ(gid)).
		Exec(ctx); err != nil {
		return rollback(tx, err)
	}

	// 3. Delete closure records where this group is a descendant
	if _, err := tx.MemberGroupClosure.Delete().
		Where(membergroupclosure.DescendantGroupIDEQ(gid)).
		Exec(ctx); err != nil {
		return rollback(tx, err)
	}

	// 4. Delete the group itself (MemberGroup)
	if _, err := tx.MemberGroup.Delete().
		Where(membergroup.ID(gid)).
		Exec(ctx); err != nil {
		return rollback(tx, err)
	}

	return tx.Commit()
}

func NewAdminGroupRepo(data *Data, logger *slog.Logger) biz.AdminGroupRepo {
	return &adminGroupRepo{
		data:   data,
		logger: logger,
	}
}

var _ biz.AdminGroupRepo = adminGroupRepo{}
