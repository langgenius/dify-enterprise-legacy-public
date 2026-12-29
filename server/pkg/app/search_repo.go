package app

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyaccount"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	dify_predicate "github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenant"
)

// SearchRepo searches apps in the Dify database across all workspaces.
type SearchRepo interface {
	Search(ctx context.Context, q SearchQuery, excludeIDs []string) ([]*App, int32, error)
}

type searchRepo struct {
	difyClient *dify_ent.Client
	logger     *slog.Logger
}

func NewSearchRepo(difyClient data.DifyClient, logger *slog.Logger) SearchRepo {
	return &searchRepo{difyClient: difyClient, logger: logger}
}

func (r *searchRepo) Search(ctx context.Context, q SearchQuery, excludeIDs []string) ([]*App, int32, error) {
	ps := make([]dify_predicate.DifyApp, 0, 4)

	if q.Name != "" {
		ps = append(ps, difyapp.NameContainsFold(q.Name))
	}
	if q.WorkspaceID != "" {
		uid, err := uuid.Parse(q.WorkspaceID)
		if err != nil {
			return nil, 0, ErrorInvalidID
		}
		ps = append(ps, difyapp.TenantID(uid))
	}
	if len(excludeIDs) > 0 {
		excludeUUIDs := make([]uuid.UUID, 0, len(excludeIDs))
		for _, id := range excludeIDs {
			uid, err := uuid.Parse(id)
			if err != nil {
				continue
			}
			excludeUUIDs = append(excludeUUIDs, uid)
		}
		if len(excludeUUIDs) > 0 {
			ps = append(ps, difyapp.IDNotIn(excludeUUIDs...))
		}
	}

	baseQuery := r.difyClient.DifyApp.Query()
	if len(ps) > 0 {
		baseQuery = baseQuery.Where(ps...)
	}

	total, err := baseQuery.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}

	limit := q.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	page := q.Page
	if page <= 0 {
		page = 1
	}
	offset := int((page - 1) * limit)

	rows, err := baseQuery.
		Order(dify_ent.Asc(difyapp.FieldName), dify_ent.Asc(difyapp.FieldID)).
		Limit(int(limit)).
		Offset(offset).
		All(ctx)
	if err != nil {
		return nil, 0, err
	}

	apps := make([]*App, len(rows))
	for i, row := range rows {
		apps[i] = &App{
			ID:             row.ID.String(),
			Name:           row.Name,
			WorkspaceID:    row.TenantID.String(),
			Status:         row.Status,
			Mode:           row.Mode,
			Icon:           row.Icon,
			IconType:       row.IconType,
			IconBackground: row.IconBackground,
		}
	}

	r.enrichApps(ctx, apps, rows)
	return apps, int32(total), nil
}

func (r *searchRepo) enrichApps(ctx context.Context, apps []*App, rows []*dify_ent.DifyApp) {
	if len(rows) == 0 {
		return
	}

	tenantIDs := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		tenantIDs = append(tenantIDs, row.TenantID)
	}
	tenantMap := make(map[string]string)
	if len(tenantIDs) > 0 {
		tenants, err := r.difyClient.Tenant.Query().
			Where(tenant.IDIn(tenantIDs...)).
			All(ctx)
		if err != nil {
			r.logger.Error("failed to fetch tenant metadata", "error", err)
		} else {
			for _, t := range tenants {
				tenantMap[t.ID.String()] = t.Name
			}
		}
	}

	creatorIDs := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		if row.CreatedBy != uuid.Nil {
			creatorIDs = append(creatorIDs, row.CreatedBy)
		}
	}
	accountMap := make(map[string]string)
	if len(creatorIDs) > 0 {
		accounts, err := r.difyClient.DifyAccount.Query().
			Where(difyaccount.IDIn(creatorIDs...)).
			All(ctx)
		if err != nil {
			r.logger.Error("failed to fetch account metadata", "error", err)
		} else {
			for _, acc := range accounts {
				accountMap[acc.ID.String()] = acc.Name
			}
		}
	}

	// rows and apps share the same index order
	for i, row := range rows {
		if name, ok := tenantMap[row.TenantID.String()]; ok {
			apps[i].WorkspaceName = name
		}
		if row.CreatedBy != uuid.Nil {
			apps[i].CreatedByName = accountMap[row.CreatedBy.String()]
		}
	}
}
