package app

import (
	"context"
	"fmt"
	"log/slog"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapitoken"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difysite"
	dify_predicate "github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/pkg/errors"
)

type DifyAppRepo interface {
	Get(ctx context.Context, tenantID, appID uuid.UUID) (*DifyApp, error)
	GetNormalByID(ctx context.Context, appID uuid.UUID) (*NormalApp, error)
	ListPublishedWorkflow(ctx context.Context, tenantID string) ([]*DifyApp, error)
	ListPublishedAgent(ctx context.Context, tenantID string) ([]*DifyApp, error)
	ListNormalByIDs(ctx context.Context, ids []string, modeFilter, nameFilter string) ([]*DifyApp, error)
	GetAppCodeByID(ctx context.Context, id string) (string, error)
	LookupAppIDByCode(ctx context.Context, code string) (string, error)
	GetAppIDByToken(ctx context.Context, token string) (string, error)
	GetAppIDByCode(ctx context.Context, code string) (string, error)
	GetAppByCode(ctx context.Context, code string) (*Site, error)
	IsWebAppReadyForVisit(ctx context.Context, code string) (bool, error)
}

// AppRepo is an alias for DifyAppRepo (enterprise and identity callers).
type AppRepo = DifyAppRepo

type NormalApp struct {
	TenantID uuid.UUID
	Mode     string
}

const difyAppStatusNormal = "normal"
const listByIDsChunkSize = 500

type difyAppRepo struct {
	difyClient *dify_ent.Client
	logger     *slog.Logger
}

func NewDifyAppRepo(difyClient data.DifyClient, logger *slog.Logger) DifyAppRepo {
	return &difyAppRepo{
		difyClient: difyClient,
		logger:     logger,
	}
}

func (r *difyAppRepo) Get(ctx context.Context, tenantID, appID uuid.UUID) (*DifyApp, error) {
	row, err := r.difyClient.DifyApp.Query().
		Where(difyapp.ID(appID), difyapp.TenantID(tenantID)).
		Only(ctx)
	if data.IsNotFound(err) {
		return nil, ErrAppNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("app: query app: %w", err)
	}
	return convertDifyAppToBiz(row), nil
}

func (r *difyAppRepo) GetNormalByID(ctx context.Context, appID uuid.UUID) (*NormalApp, error) {
	row, err := r.difyClient.DifyApp.Query().
		Where(difyapp.ID(appID), difyapp.Status(difyAppStatusNormal)).
		Only(ctx)
	if data.IsNotFound(err) {
		return nil, ErrAppNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("app: query normal app: %w", err)
	}
	return &NormalApp{TenantID: row.TenantID, Mode: row.Mode}, nil
}

func (r *difyAppRepo) ListPublishedWorkflow(ctx context.Context, tenantID string) ([]*DifyApp, error) {
	tenantUUID, err := uuid.Parse(tenantID)
	if err != nil {
		return nil, ErrorInvalidID
	}

	// workflow_id not null
	workflowIDNotNull := func(s *sql.Selector) {
		s.Where(sql.NotNull(difyapp.FieldWorkflowID))
	}

	apps, err := r.difyClient.DifyApp.Query().
		Where(workflowIDNotNull, difyapp.TenantID(tenantUUID)).
		All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list published workflow apps")
	}
	return convertDifyAppsToBiz(apps), nil
}

func (r *difyAppRepo) ListPublishedAgent(ctx context.Context, tenantID string) ([]*DifyApp, error) {
	tenantUUID, err := uuid.Parse(tenantID)
	if err != nil {
		return nil, ErrorInvalidID
	}

	// app_model_config_id not null
	appModelConfigIDNotNull := func(s *sql.Selector) {
		s.Where(sql.NotNull(difyapp.FieldAppModelConfigID))
	}

	apps, err := r.difyClient.DifyApp.Query().
		Where(appModelConfigIDNotNull, difyapp.TenantID(tenantUUID)).
		All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list published agent apps")
	}
	return convertDifyAppsToBiz(apps), nil
}

func (r *difyAppRepo) ListNormalByIDs(ctx context.Context, ids []string, modeFilter, nameFilter string) ([]*DifyApp, error) {
	if len(ids) == 0 {
		return []*DifyApp{}, nil
	}
	out := make([]*DifyApp, 0, len(ids))
	for start := 0; start < len(ids); start += listByIDsChunkSize {
		end := min(start+listByIDsChunkSize, len(ids))
		chunk := ids[start:end]
		uuids := make([]uuid.UUID, 0, len(chunk))
		for _, id := range chunk {
			uid, err := uuid.Parse(id)
			if err != nil {
				return nil, ErrorInvalidID
			}
			uuids = append(uuids, uid)
		}
		predicates := []dify_predicate.DifyApp{
			difyapp.IDIn(uuids...),
			difyapp.Status(difyAppStatusNormal),
		}
		if modeFilter != "" {
			predicates = append(predicates, difyapp.Mode(modeFilter))
		}
		if nameFilter != "" {
			predicates = append(predicates, difyapp.NameContainsFold(nameFilter))
		}
		apps, err := r.difyClient.DifyApp.Query().Where(predicates...).All(ctx)
		if err != nil {
			return nil, errors.Wrap(err, "failed to list dify apps by ids")
		}
		out = append(out, convertDifyAppsToBiz(apps)...)
	}
	return out, nil
}

func convertDifyAppToBiz(app *dify_ent.DifyApp) *DifyApp {
	result := &DifyApp{
		ID:             app.ID.String(),
		TenantID:       app.TenantID.String(),
		Name:           app.Name,
		Mode:           app.Mode,
		IconType:       app.IconType,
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
		result.AppModelConfigID = app.AppModelConfigID.String()
	}
	if app.WorkflowID != uuid.Nil {
		result.WorkflowID = app.WorkflowID.String()
	}
	return result
}

func convertDifyAppsToBiz(apps []*dify_ent.DifyApp) []*DifyApp {
	result := make([]*DifyApp, 0, len(apps))
	for _, entApp := range apps {
		result = append(result, convertDifyAppToBiz(entApp))
	}
	return result
}

func (r *difyAppRepo) GetAppCodeByID(ctx context.Context, id string) (string, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return "", fmt.Errorf("invalid app id: %s", id)
	}
	row, err := r.difyClient.DifySite.Query().Where(difysite.AppID(uid)).First(ctx)
	if data.IsNotFound(err) {
		return "", fmt.Errorf("app with id %s not found", id)
	}
	if err != nil {
		return "", err
	}
	return row.Code, nil
}

func (r *difyAppRepo) LookupAppIDByCode(ctx context.Context, code string) (string, error) {
	row, err := r.difyClient.DifySite.Query().Where(difysite.Code(code)).First(ctx)
	if data.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return row.AppID.String(), nil
}

func (r *difyAppRepo) GetAppIDByToken(ctx context.Context, token string) (string, error) {
	row, err := r.difyClient.DifyApiToken.Query().Where(difyapitoken.Token(token)).First(ctx)
	if data.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return row.AppID.String(), nil
}

func (r *difyAppRepo) GetAppIDByCode(ctx context.Context, code string) (string, error) {
	appID, err := r.LookupAppIDByCode(ctx, code)
	if err != nil {
		return "", err
	}
	if appID == "" {
		return "", ErrorAppNotFound
	}
	return appID, nil
}

func (r *difyAppRepo) GetAppByCode(ctx context.Context, code string) (*Site, error) {
	row, err := r.difyClient.DifySite.Query().Where(difysite.Code(code)).First(ctx)
	if data.IsNotFound(err) {
		return nil, ErrorAppNotFound
	}
	if err != nil {
		return nil, err
	}
	return &Site{
		AppCode: row.Code,
		AppID:   row.AppID.String(),
		Title:   row.Title,
	}, nil
}

func (r *difyAppRepo) IsWebAppReadyForVisit(ctx context.Context, code string) (bool, error) {
	site, err := r.difyClient.DifySite.Query().Where(difysite.Code(code), difysite.Status("normal")).First(ctx)
	if data.IsNotFound(err) {
		return false, ErrorAppNotFound
	}
	if err != nil {
		return false, err
	}

	_, err = r.difyClient.DifyApp.Query().Where(difyapp.ID(site.AppID), difyapp.Status("normal"), difyapp.EnableSite(true)).First(ctx)
	if err != nil {
		return false, ErrorAppNotFound
	}

	return true, nil
}
