package data

import (
	"context"
	"log/slog"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type difyAppRepo struct {
	data   *Data
	logger *slog.Logger
}

func NewDifyAppRepo(data *Data, logger *slog.Logger) biz.DifyAppRepo {
	return &difyAppRepo{data: data, logger: logger}
}

func (r *difyAppRepo) buildSelector(ctx context.Context, selector *biz.DifyAppSelector) ([]predicate.DifyApp, error) {
	predicates := make([]predicate.DifyApp, 0)
	if selector.ID != "" {
		predicates = append(predicates, difyapp.ID(uuid.MustParse(selector.ID)))
	}
	if selector.IDIn != nil {
		ids := make([]uuid.UUID, 0, len(selector.IDIn))
		for _, id := range selector.IDIn {
			ids = append(ids, uuid.MustParse(id))
		}
		predicates = append(predicates, difyapp.IDIn(ids...))
	}
	if selector.AppModelConfigID != "" {
		predicates = append(predicates, difyapp.AppModelConfigID(uuid.MustParse(selector.AppModelConfigID)))
	}
	if selector.Mode != "" {
		predicates = append(predicates, difyapp.Mode(selector.Mode))
	}
	if selector.ModeIn != nil {
		predicates = append(predicates, difyapp.ModeIn(selector.ModeIn...))
	}
	return predicates, nil
}

func (r *difyAppRepo) Get(ctx context.Context, selector *biz.DifyAppSelector) (*biz.DifyApp, error) {
	predicates, err := r.buildSelector(ctx, selector)
	if err != nil {
		return nil, err
	}
	app, err := r.data.difyClient.DifyApp.Query().Where(predicates...).First(ctx)
	if err != nil {
		return nil, err
	}
	return convertDifyAppToBiz(app), nil
}

func (r *difyAppRepo) List(ctx context.Context, selector *biz.DifyAppSelector, offset int, limit int) ([]*biz.DifyApp, error) {
	predicates, err := r.buildSelector(ctx, selector)
	if err != nil {
		return nil, err
	}
	apps, err := r.data.difyClient.DifyApp.Query().Where(predicates...).Offset(offset).Limit(limit).All(ctx)
	if err != nil {
		return nil, err
	}
	return convertDifyAppsToBiz(apps), nil
}

func (r *difyAppRepo) ListWithoutPagination(ctx context.Context, selector *biz.DifyAppSelector) ([]*biz.DifyApp, error) {
	predicates, err := r.buildSelector(ctx, selector)
	if err != nil {
		return nil, err
	}
	apps, err := r.data.difyClient.DifyApp.Query().Where(predicates...).All(ctx)
	if err != nil {
		return nil, err
	}
	return convertDifyAppsToBiz(apps), nil
}

func (r *difyAppRepo) ListPublishedWorkflow(ctx context.Context, tenantID string) ([]*biz.DifyApp, error) {
	tenantUUID := uuid.MustParse(tenantID)
	// workflow id not null
	workflowIDNotNull := func(s *sql.Selector) {
		s.Where(sql.NotNull(difyapp.FieldWorkflowID))
	}
	apps, err := r.data.difyClient.DifyApp.Query().Where(workflowIDNotNull, difyapp.TenantID(tenantUUID)).All(ctx)
	if err != nil {
		return nil, err
	}
	return convertDifyAppsToBiz(apps), nil
}

func (r *difyAppRepo) ListPublishedAgent(ctx context.Context, tenantID string) ([]*biz.DifyApp, error) {
	tenantUUID := uuid.MustParse(tenantID)
	// app model config id not null
	appModelConfigIDNotNull := func(s *sql.Selector) {
		s.Where(sql.NotNull(difyapp.FieldAppModelConfigID))
	}
	apps, err := r.data.difyClient.DifyApp.Query().Where(appModelConfigIDNotNull, difyapp.TenantID(tenantUUID)).All(ctx)
	if err != nil {
		return nil, err
	}
	return convertDifyAppsToBiz(apps), nil
}

func convertDifyAppsToBiz(apps []*dify_ent.DifyApp) []*biz.DifyApp {
	res := make([]*biz.DifyApp, 0, len(apps))
	for _, app := range apps {
		res = append(res, convertDifyAppToBiz(app))
	}
	return res
}

func convertDifyAppToBiz(app *dify_ent.DifyApp) *biz.DifyApp {
	resp := &biz.DifyApp{
		ID: app.ID.String(),

		TenantID:       app.TenantID.String(),
		Name:           app.Name,
		Mode:           app.Mode,
		Icon:           app.Icon,
		IconBackground: app.IconBackground,
		Status:         app.Status,
		EnableSite:     app.EnableSite,
		EnableAPI:      app.EnableAPI,
		APIRpm:         app.APIRpm,
		APIRph:         app.APIRph,
		IsDemo:         app.IsDemo,
		IsPublic:       app.IsPublic,
		CreatedAt:      app.CreatedAt,
		UpdatedAt:      app.UpdatedAt,
		IsUniversal:    app.IsUniversal,
	}

	if app.AppModelConfigID != uuid.Nil {
		resp.AppModelConfigID = app.AppModelConfigID.String()
	}
	if app.WorkflowID != uuid.Nil {
		resp.WorkflowID = app.WorkflowID.String()
	}
	return resp
}
