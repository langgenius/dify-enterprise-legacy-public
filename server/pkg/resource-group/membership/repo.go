package membership

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyaccount"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenant"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/resourcegroupapp"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
)

type Repo interface {
	Add(ctx context.Context, groupID string, appIDs []string) error
	Restore(ctx context.Context, apps []*rg.ResourceGroupApp) error
	Remove(ctx context.Context, groupID string, appID string) error
	ListByGroupID(ctx context.Context, groupID string, op ListOption) ([]*rg.ResourceGroupApp, *Pagination, error)
	ListGroupIDsByAppID(ctx context.Context, appID string) ([]string, error)
	// ListByAppIDRaw returns the raw resource group app memberships for an app, without Dify enrichment.
	ListByAppIDRaw(ctx context.Context, appID string) ([]*rg.ResourceGroupApp, error)
	ListAll(ctx context.Context) (map[string][]string, error)
	DeleteByGroupID(ctx context.Context, groupID string) error
	// ListAllByGroupIDRaw returns all app memberships for a group from the enterprise DB cache.
	// An optional Selector enables DB-level filtering by app name and workspace ID.
	ListAllByGroupIDRaw(ctx context.Context, groupID string, s *Selector) ([]*rg.ResourceGroupApp, error)
	// CountByGroupIDs returns the app count per group ID.
	CountByGroupIDs(ctx context.Context, groupIDs []string) (map[string]int64, error)
	// UpdateCachedFields updates cached metadata for a single app membership.
	// Used by the background refresh goroutine. Skipped for deleted apps (caller responsibility).
	UpdateCachedFields(ctx context.Context, groupID string, app *rg.ResourceGroupApp) error
	// RefreshCachedFields re-enriches all app memberships in a group from the Dify DB and
	// persists the updated metadata (app_name, app_status, workspace fields).
	RefreshCachedFields(ctx context.Context, groupID string) error
	// SearchAvailableApps returns apps not already in the given group, with optional name and workspace name filters.
	SearchAvailableApps(ctx context.Context, excludeGroupID, query, workspaceName string, page, limit int32) ([]*rg.ResourceGroupApp, int64, error)
}

type repo struct {
	enterpriseClient *enterprise_ent.Client
	difyClient       *dify_ent.Client
	logger           *slog.Logger
}

func NewRepo(enterpriseClient data.EnterpriseClient, difyClient data.DifyClient, logger *slog.Logger) Repo {
	return &repo{
		enterpriseClient: enterpriseClient,
		difyClient:       difyClient,
		logger:           logger,
	}
}

func (r *repo) Add(ctx context.Context, groupID string, appIDs []string) error {
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return rg.ErrInvalidID
	}

	appUUIDs := make([]uuid.UUID, 0, len(appIDs))
	for _, appID := range appIDs {
		uid, err := uuid.Parse(appID)
		if err != nil {
			continue
		}
		appUUIDs = append(appUUIDs, uid)
	}
	if len(appUUIDs) == 0 {
		return nil
	}

	// Enrich metadata before insert so rows are never written with empty fields.
	stubs := make([]*rg.ResourceGroupApp, len(appUUIDs))
	for i, uid := range appUUIDs {
		stubs[i] = &rg.ResourceGroupApp{AppID: uid.String()}
	}
	r.enrichApps(ctx, stubs)

	builders := make([]*enterprise_ent.ResourceGroupAppCreate, 0, len(appUUIDs))
	for _, a := range stubs {
		uid, _ := uuid.Parse(a.AppID)
		builders = append(builders, r.enterpriseClient.ResourceGroupApp.Create().
			SetResourceGroupID(gid).
			SetAppID(uid).
			SetAppName(a.AppName).
			SetAppStatus(int32(a.AppStatus)).
			SetWorkspaceID(a.WorkspaceID).
			SetWorkspaceName(a.WorkspaceName))
	}
	return r.enterpriseClient.ResourceGroupApp.CreateBulk(builders...).
		OnConflictColumns(resourcegroupapp.FieldResourceGroupID, resourcegroupapp.FieldAppID).
		Ignore().
		Exec(ctx)
}

func (r *repo) Restore(ctx context.Context, apps []*rg.ResourceGroupApp) error {
	if len(apps) == 0 {
		return nil
	}
	builders := make([]*enterprise_ent.ResourceGroupAppCreate, 0, len(apps))
	for _, app := range apps {
		gid, gidErr := uuid.Parse(app.ResourceGroupID)
		if gidErr != nil {
			continue
		}
		aid, aidErr := uuid.Parse(app.AppID)
		if aidErr != nil {
			continue
		}
		builders = append(builders, r.enterpriseClient.ResourceGroupApp.Create().
			SetResourceGroupID(gid).
			SetAppID(aid).
			SetAppName(app.AppName).
			SetAppStatus(int32(app.AppStatus)).
			SetWorkspaceID(app.WorkspaceID).
			SetWorkspaceName(app.WorkspaceName))
	}
	if len(builders) == 0 {
		return nil
	}
	return r.enterpriseClient.ResourceGroupApp.CreateBulk(builders...).
		OnConflictColumns(resourcegroupapp.FieldResourceGroupID, resourcegroupapp.FieldAppID).
		Ignore().
		Exec(ctx)
}

func (r *repo) Remove(ctx context.Context, groupID string, appID string) error {
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return rg.ErrInvalidID
	}
	aid, err := uuid.Parse(appID)
	if err != nil {
		return rg.ErrInvalidID
	}
	_, err = r.enterpriseClient.ResourceGroupApp.Delete().
		Where(
			resourcegroupapp.ResourceGroupID(gid),
			resourcegroupapp.AppID(aid),
		).Exec(ctx)
	return err
}

func rowToApp(row *enterprise_ent.ResourceGroupApp) *rg.ResourceGroupApp {
	return &rg.ResourceGroupApp{
		ID:              row.ID.String(),
		ResourceGroupID: row.ResourceGroupID.String(),
		AppID:           row.AppID.String(),
		AppName:         row.AppName,
		AppStatus:       v1.AppStatus(row.AppStatus),
		WorkspaceID:     row.WorkspaceID,
		WorkspaceName:   row.WorkspaceName,
		CreatedAt:       row.CreatedAt,
	}
}

func (r *repo) ListByGroupID(ctx context.Context, groupID string, op ListOption) ([]*rg.ResourceGroupApp, *Pagination, error) {
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return nil, nil, rg.ErrInvalidID
	}

	ps := []predicate.ResourceGroupApp{resourcegroupapp.ResourceGroupID(gid)}
	if op.Selector != nil {
		if op.Selector.AppName != "" {
			ps = append(ps, resourcegroupapp.AppNameContainsFold(op.Selector.AppName))
		}
		if op.Selector.WorkspaceID != "" {
			ps = append(ps, resourcegroupapp.WorkspaceID(op.Selector.WorkspaceID))
		}
	}

	baseQuery := r.enterpriseClient.ResourceGroupApp.Query().Where(ps...)

	total, err := baseQuery.Clone().Count(ctx)
	if err != nil {
		return nil, nil, err
	}

	limit := op.ResultPerPage
	offset := pagination.CalcOffset(op.PageNumber, limit)

	q := baseQuery.Limit(int(limit)).Offset(offset)
	switch op.SortBy {
	case v1.SortField_SORT_FIELD_APP_NAME:
		if op.SortOrder == v1.SortOrder_SORT_ORDER_ASC {
			q = q.Order(enterprise_ent.Asc(resourcegroupapp.FieldAppName))
		} else {
			q = q.Order(enterprise_ent.Desc(resourcegroupapp.FieldAppName))
		}
	default:
		if op.SortOrder == v1.SortOrder_SORT_ORDER_ASC {
			q = q.Order(enterprise_ent.Asc(resourcegroupapp.FieldCreatedAt))
		} else {
			q = q.Order(enterprise_ent.Desc(resourcegroupapp.FieldCreatedAt))
		}
	}
	q = q.Order(enterprise_ent.Asc(resourcegroupapp.FieldID))

	rows, err := q.All(ctx)
	if err != nil {
		return nil, nil, err
	}

	apps := make([]*rg.ResourceGroupApp, len(rows))
	for i, row := range rows {
		apps[i] = rowToApp(row)
	}

	r.enrichApps(ctx, apps)
	return apps, pagination.BuildPagination(int32(total), limit, op.PageNumber), nil
}

func (r *repo) ListGroupIDsByAppID(ctx context.Context, appID string) ([]string, error) {
	aid, err := uuid.Parse(appID)
	if err != nil {
		return nil, rg.ErrInvalidID
	}
	rows, err := r.enterpriseClient.ResourceGroupApp.Query().
		Where(resourcegroupapp.AppID(aid)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	groupIDs := make([]string, len(rows))
	for i, row := range rows {
		groupIDs[i] = row.ResourceGroupID.String()
	}
	return groupIDs, nil
}

func (r *repo) ListByAppIDRaw(ctx context.Context, appID string) ([]*rg.ResourceGroupApp, error) {
	aid, err := uuid.Parse(appID)
	if err != nil {
		return nil, rg.ErrInvalidID
	}
	rows, err := r.enterpriseClient.ResourceGroupApp.Query().
		Where(resourcegroupapp.AppID(aid)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	apps := make([]*rg.ResourceGroupApp, len(rows))
	for i, row := range rows {
		apps[i] = rowToApp(row)
	}
	return apps, nil
}

func (r *repo) ListAll(ctx context.Context) (map[string][]string, error) {
	rows, err := r.enterpriseClient.ResourceGroupApp.Query().All(ctx)
	if err != nil {
		return nil, err
	}
	// app_id → []group_ids
	mapping := make(map[string][]string)
	for _, row := range rows {
		gid := row.ResourceGroupID.String()
		aid := row.AppID.String()
		mapping[aid] = append(mapping[aid], gid)
	}
	return mapping, nil
}

func (r *repo) DeleteByGroupID(ctx context.Context, groupID string) error {
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return rg.ErrInvalidID
	}
	_, err = r.enterpriseClient.ResourceGroupApp.Delete().
		Where(resourcegroupapp.ResourceGroupID(gid)).
		Exec(ctx)
	return err
}

func (r *repo) ListAllByGroupIDRaw(ctx context.Context, groupID string, s *Selector) ([]*rg.ResourceGroupApp, error) {
	uid, err := uuid.Parse(groupID)
	if err != nil {
		return nil, rg.ErrInvalidID
	}
	predicates := []predicate.ResourceGroupApp{resourcegroupapp.ResourceGroupID(uid)}
	if s != nil {
		if s.AppName != "" {
			predicates = append(predicates, resourcegroupapp.AppNameContainsFold(s.AppName))
		}
		if s.WorkspaceID != "" {
			predicates = append(predicates, resourcegroupapp.WorkspaceID(s.WorkspaceID))
		}
		if s.WorkspaceName != "" {
			predicates = append(predicates, resourcegroupapp.WorkspaceNameEqualFold(s.WorkspaceName))
		}
		if s.NameQuery != "" {
			predicates = append(predicates, resourcegroupapp.Or(
				resourcegroupapp.AppNameContainsFold(s.NameQuery),
				resourcegroupapp.WorkspaceNameContainsFold(s.NameQuery),
			))
		}
	}
	rows, err := r.enterpriseClient.ResourceGroupApp.Query().
		Where(predicates...).
		Order(enterprise_ent.Asc(resourcegroupapp.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	apps := make([]*rg.ResourceGroupApp, len(rows))
	for i, row := range rows {
		apps[i] = rowToApp(row)
	}
	return apps, nil
}

func (r *repo) CountByGroupIDs(ctx context.Context, groupIDs []string) (map[string]int64, error) {
	if len(groupIDs) == 0 {
		return map[string]int64{}, nil
	}
	gidUUIDs := make([]uuid.UUID, 0, len(groupIDs))
	for _, id := range groupIDs {
		uid, err := uuid.Parse(id)
		if err != nil {
			continue
		}
		gidUUIDs = append(gidUUIDs, uid)
	}
	if len(gidUUIDs) == 0 {
		return map[string]int64{}, nil
	}
	var results []struct {
		ResourceGroupID uuid.UUID `json:"resource_group_id"`
		Count           int       `json:"count"`
	}
	err := r.enterpriseClient.ResourceGroupApp.Query().
		Where(resourcegroupapp.ResourceGroupIDIn(gidUUIDs...)).
		GroupBy(resourcegroupapp.FieldResourceGroupID).
		Aggregate(enterprise_ent.Count()).
		Scan(ctx, &results)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(results))
	for _, r := range results {
		out[r.ResourceGroupID.String()] = int64(r.Count)
	}
	return out, nil
}

func (r *repo) RefreshCachedFields(ctx context.Context, groupID string) error {
	apps, err := r.ListAllByGroupIDRaw(ctx, groupID, nil)
	if err != nil {
		return err
	}
	r.enrichApps(ctx, apps)
	for _, a := range apps {
		if err := r.UpdateCachedFields(ctx, groupID, a); err != nil {
			r.logger.Warn("failed to refresh cached fields", "group_id", groupID, "app_id", a.AppID, "error", err)
		}
	}
	return nil
}

func (r *repo) UpdateCachedFields(ctx context.Context, groupID string, a *rg.ResourceGroupApp) error {
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return rg.ErrInvalidID
	}
	aid, err := uuid.Parse(a.AppID)
	if err != nil {
		return rg.ErrInvalidID
	}
	return r.enterpriseClient.ResourceGroupApp.Update().
		Where(
			resourcegroupapp.ResourceGroupID(gid),
			resourcegroupapp.AppID(aid),
		).
		SetAppName(a.AppName).
		SetAppStatus(int32(a.AppStatus)).
		SetWorkspaceID(a.WorkspaceID).
		SetWorkspaceName(a.WorkspaceName).
		Exec(ctx)
}

func (r *repo) SearchAvailableApps(ctx context.Context, excludeGroupID, query, workspaceName string, page, limit int32) ([]*rg.ResourceGroupApp, int64, error) {
	var excludedUUIDs []uuid.UUID
	if excludeGroupID != "" {
		gid, err := uuid.Parse(excludeGroupID)
		if err != nil {
			return nil, 0, rg.ErrInvalidID
		}
		rows, err := r.enterpriseClient.ResourceGroupApp.Query().
			Where(resourcegroupapp.ResourceGroupID(gid)).
			Select(resourcegroupapp.FieldAppID).
			All(ctx)
		if err != nil {
			return nil, 0, err
		}
		for _, row := range rows {
			excludedUUIDs = append(excludedUUIDs, row.AppID)
		}
	}

	q := r.difyClient.DifyApp.Query()
	if len(excludedUUIDs) > 0 {
		q = q.Where(difyapp.IDNotIn(excludedUUIDs...))
	}
	if query != "" {
		q = q.Where(difyapp.NameContainsFold(query))
	}
	if workspaceName != "" {
		tenants, err := r.difyClient.Tenant.Query().
			Where(tenant.NameEqualFold(workspaceName)).
			Select(tenant.FieldID).
			All(ctx)
		if err != nil {
			return nil, 0, err
		}
		// Short-circuit: no matching tenant means no matching app; skip empty
		// TenantIDIn(...) which would otherwise produce an always-false IN ().
		if len(tenants) == 0 {
			return nil, 0, nil
		}
		tenantIDs := make([]uuid.UUID, len(tenants))
		for i, t := range tenants {
			tenantIDs[i] = t.ID
		}
		q = q.Where(difyapp.TenantIDIn(tenantIDs...))
	}

	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	difyApps, err := q.Limit(int(limit)).Offset(pagination.CalcOffset(page, limit)).All(ctx)
	if err != nil {
		return nil, 0, err
	}
	apps := make([]*rg.ResourceGroupApp, len(difyApps))
	for i, da := range difyApps {
		apps[i] = &rg.ResourceGroupApp{AppID: da.ID.String()}
	}
	r.enrichAppsWith(ctx, apps, difyApps)
	return apps, int64(total), nil
}

func (r *repo) enrichApps(ctx context.Context, apps []*rg.ResourceGroupApp) {
	if len(apps) == 0 {
		return
	}
	appUUIDs := make([]uuid.UUID, 0, len(apps))
	for _, a := range apps {
		uid, err := uuid.Parse(a.AppID)
		if err != nil {
			continue
		}
		appUUIDs = append(appUUIDs, uid)
	}
	if len(appUUIDs) == 0 {
		return
	}
	difyApps, err := r.difyClient.DifyApp.Query().
		Where(difyapp.IDIn(appUUIDs...)).
		All(ctx)
	if err != nil {
		r.logger.Error("failed to fetch app metadata from dify DB", "error", err)
		return
	}
	r.enrichAppsWith(ctx, apps, difyApps)
}

func (r *repo) enrichAppsWith(ctx context.Context, apps []*rg.ResourceGroupApp, difyApps []*dify_ent.DifyApp) {
	if len(apps) == 0 || len(difyApps) == 0 {
		return
	}

	appMap := make(map[string]*dify_ent.DifyApp, len(difyApps))
	for _, a := range difyApps {
		appMap[a.ID.String()] = a
	}

	tenantIDs := make([]uuid.UUID, 0, len(difyApps))
	for _, a := range difyApps {
		tenantIDs = append(tenantIDs, a.TenantID)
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

	creatorIDs := make([]uuid.UUID, 0, len(difyApps))
	for _, a := range difyApps {
		if a.CreatedBy != uuid.Nil {
			creatorIDs = append(creatorIDs, a.CreatedBy)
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

	for _, a := range apps {
		da, ok := appMap[a.AppID]
		if !ok {
			a.AppStatus = v1.AppStatus_APP_STATUS_DELETED
			continue
		}
		if da.WorkflowID != uuid.Nil || da.AppModelConfigID != uuid.Nil {
			a.AppStatus = v1.AppStatus_APP_STATUS_PUBLISHED
		} else {
			a.AppStatus = v1.AppStatus_APP_STATUS_UNPUBLISHED
		}
		a.AppName = da.Name
		a.WorkspaceID = da.TenantID.String()
		a.Icon = da.Icon
		a.IconType = da.IconType
		a.IconBackground = da.IconBackground
		if name, ok := tenantMap[a.WorkspaceID]; ok {
			a.WorkspaceName = name
		}
		if da.CreatedBy != uuid.Nil {
			a.CreatedByName = accountMap[da.CreatedBy.String()]
		}
	}
}
