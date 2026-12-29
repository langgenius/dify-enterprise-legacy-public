package group

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/resourcegroup"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/tokenstate"
)

type Repo interface {
	Get(ctx context.Context, id string) (*rg.ResourceGroup, error)
	// GetByIDs returns resource groups for the given IDs. Missing IDs are silently omitted.
	GetByIDs(ctx context.Context, ids []string) ([]*rg.ResourceGroup, error)
	Create(ctx context.Context, g *rg.ResourceGroup) (*rg.ResourceGroup, error)
	Update(ctx context.Context, g *rg.ResourceGroup) (*rg.ResourceGroup, error)
	Delete(ctx context.Context, id string) error
	List(ctx context.Context, op ListOption) ([]*rg.ResourceGroup, *Pagination, error)
	FindByName(ctx context.Context, name string) (*rg.ResourceGroup, error)
	// ListAll returns all resource groups without pagination.
	// An optional name filter (case-insensitive partial match) is applied at the DB level.
	ListAll(ctx context.Context, name string) ([]*rg.ResourceGroup, error)
	// ReconcileTokenLimitReachedAt recomputes and persists token_limit_reached_at.
	ReconcileTokenLimitReachedAt(ctx context.Context, id string) error
	// UpdateLimitReachedAt persists rpm/concurrency/token reached timestamps. Nil clears the field.
	UpdateLimitReachedAt(ctx context.Context, id string, rpmAt, concurrencyAt, tokenAt *time.Time) error
}

type repo struct {
	client *enterprise_ent.Client
	logger *slog.Logger
}

func NewRepo(enterpriseClient data.EnterpriseClient, logger *slog.Logger) Repo {
	return &repo{
		client: enterpriseClient,
		logger: logger,
	}
}

func (r *repo) Get(ctx context.Context, id string) (*rg.ResourceGroup, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, rg.ErrInvalidID
	}
	row, err := r.client.ResourceGroup.Get(ctx, uid)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, rg.ErrGroupNotFound
		}
		return nil, err
	}
	return toResourceGroup(row), nil
}

func (r *repo) GetByIDs(ctx context.Context, ids []string) ([]*rg.ResourceGroup, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	uids := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		uid, err := uuid.Parse(id)
		if err != nil {
			continue
		}
		uids = append(uids, uid)
	}
	if len(uids) == 0 {
		return nil, nil
	}
	rows, err := r.client.ResourceGroup.Query().
		Where(resourcegroup.IDIn(uids...)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	groups := make([]*rg.ResourceGroup, len(rows))
	for i, row := range rows {
		groups[i] = toResourceGroup(row)
	}
	return groups, nil
}

func (r *repo) Create(ctx context.Context, g *rg.ResourceGroup) (*rg.ResourceGroup, error) {
	row, err := r.client.ResourceGroup.Create().
		SetName(g.Name).
		SetDescription(g.Description).
		SetEnabled(g.Enabled).
		SetTokenQuota(g.TokenQuota).
		SetTokenAction(int32(g.TokenAction)).
		SetRpmLimit(g.RPMLimit).
		SetRpmAction(int32(g.RPMAction)).
		SetConcurrencyLimit(g.ConcurrencyLimit).
		SetConcurrencyAction(int32(g.ConcurrencyAction)).
		Save(ctx)
	if err != nil {
		if enterprise_ent.IsConstraintError(err) {
			return nil, rg.ErrDuplicateName
		}
		return nil, err
	}
	return toResourceGroup(row), nil
}

func (r *repo) Update(ctx context.Context, g *rg.ResourceGroup) (*rg.ResourceGroup, error) {
	uid, err := uuid.Parse(g.ID)
	if err != nil {
		return nil, rg.ErrInvalidID
	}
	row, err := r.client.ResourceGroup.UpdateOneID(uid).
		SetName(g.Name).
		SetDescription(g.Description).
		SetEnabled(g.Enabled).
		SetTokenQuota(g.TokenQuota).
		SetTokenAction(int32(g.TokenAction)).
		SetRpmLimit(g.RPMLimit).
		SetRpmAction(int32(g.RPMAction)).
		SetConcurrencyLimit(g.ConcurrencyLimit).
		SetConcurrencyAction(int32(g.ConcurrencyAction)).
		Save(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, rg.ErrGroupNotFound
		}
		if enterprise_ent.IsConstraintError(err) {
			return nil, rg.ErrDuplicateName
		}
		return nil, err
	}
	return toResourceGroup(row), nil
}

func (r *repo) Delete(ctx context.Context, id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return rg.ErrInvalidID
	}
	err = r.client.ResourceGroup.DeleteOneID(uid).Exec(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return rg.ErrGroupNotFound
		}
		return err
	}
	return nil
}

func (r *repo) List(ctx context.Context, op ListOption) ([]*rg.ResourceGroup, *Pagination, error) {
	limit := op.ResultPerPage
	offset := pagination.CalcOffset(op.PageNumber, limit)

	filters := selectorToFilters(op.Selector)
	baseQuery := r.client.ResourceGroup.Query().Where(filters...)

	total, err := baseQuery.Clone().Count(ctx)
	if err != nil {
		return nil, nil, err
	}

	rows, err := baseQuery.
		Order(enterprise_ent.Desc(resourcegroup.FieldCreatedAt), enterprise_ent.Asc(resourcegroup.FieldID)).
		Limit(int(limit)).
		Offset(offset).
		All(ctx)
	if err != nil {
		return nil, nil, err
	}

	groups := make([]*rg.ResourceGroup, len(rows))
	for i, row := range rows {
		groups[i] = toResourceGroup(row)
	}
	return groups, pagination.BuildPagination(int32(total), limit, op.PageNumber), nil
}

func (r *repo) FindByName(ctx context.Context, name string) (*rg.ResourceGroup, error) {
	row, err := r.client.ResourceGroup.Query().
		Where(resourcegroup.Name(name)).
		First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return toResourceGroup(row), nil
}

func (r *repo) ListAll(ctx context.Context, name string) ([]*rg.ResourceGroup, error) {
	q := r.client.ResourceGroup.Query().
		Order(enterprise_ent.Desc(resourcegroup.FieldCreatedAt))
	if name != "" {
		q = q.Where(resourcegroup.NameContainsFold(name))
	}
	rows, err := q.All(ctx)
	if err != nil {
		return nil, err
	}
	groups := make([]*rg.ResourceGroup, len(rows))
	for i, row := range rows {
		groups[i] = toResourceGroup(row)
	}
	return groups, nil
}

func (r *repo) ReconcileTokenLimitReachedAt(ctx context.Context, id string) error {
	_, err := tokenstate.ReconcileByGroupID(ctx, r.client, id)
	return err
}

func (r *repo) UpdateLimitReachedAt(ctx context.Context, id string, rpmAt, concurrencyAt, tokenAt *time.Time) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return rg.ErrInvalidID
	}
	q := r.client.ResourceGroup.UpdateOneID(uid)
	if rpmAt == nil {
		q = q.ClearRpmLimitReachedAt()
	} else {
		q = q.SetRpmLimitReachedAt(*rpmAt)
	}
	if concurrencyAt == nil {
		q = q.ClearConcurrencyLimitReachedAt()
	} else {
		q = q.SetConcurrencyLimitReachedAt(*concurrencyAt)
	}
	if tokenAt == nil {
		q = q.ClearTokenLimitReachedAt()
	} else {
		q = q.SetTokenLimitReachedAt(*tokenAt)
	}
	return q.Exec(ctx)
}

func selectorToFilters(s *Selector) []predicate.ResourceGroup {
	if s == nil {
		return nil
	}
	var filters []predicate.ResourceGroup
	if s.Name != "" {
		filters = append(filters, resourcegroup.NameContainsFold(s.Name))
	}
	if s.Enabled != nil {
		filters = append(filters, resourcegroup.Enabled(*s.Enabled))
	}
	return filters
}

func toResourceGroup(row *enterprise_ent.ResourceGroup) *rg.ResourceGroup {
	return &rg.ResourceGroup{
		ID:                        row.ID.String(),
		Name:                      row.Name,
		Description:               row.Description,
		Enabled:                   row.Enabled,
		TokenQuota:                row.TokenQuota,
		TokenAction:               v1.LimitAction(row.TokenAction),
		RPMLimit:                  row.RpmLimit,
		RPMAction:                 v1.LimitAction(row.RpmAction),
		ConcurrencyLimit:          row.ConcurrencyLimit,
		ConcurrencyAction:         v1.LimitAction(row.ConcurrencyAction),
		RPMLimitReachedAt:         row.RpmLimitReachedAt,
		ConcurrencyLimitReachedAt: row.ConcurrencyLimitReachedAt,
		TokenLimitReachedAt:       row.TokenLimitReachedAt,
		CreatedAt:                 row.CreatedAt,
		UpdatedAt:                 row.UpdatedAt,
	}
}
