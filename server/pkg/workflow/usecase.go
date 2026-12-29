package workflow

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyaccount"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/pipeline"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/workflow"
	"github.com/pkg/errors"
)

var (
	convertWorkflowGraph = func(entWorkflow *dify_ent.Workflow, entApp *dify_ent.DifyApp, entPipeline *dify_ent.Pipeline) *DifyWorkflow {
		icon := ""
		name := ""
		iconBackground := ""
		if entApp != nil {
			icon = entApp.Icon
			name = entApp.Name
			iconBackground = entApp.IconBackground
		}
		if entPipeline != nil && entPipeline.Edges.Datasets != nil {
			name = entPipeline.Edges.Datasets.Name
		}
		return &DifyWorkflow{
			ID:                entWorkflow.ID.String(),
			CreatedAt:         entWorkflow.CreatedAt,
			UpdatedAt:         entWorkflow.UpdatedAt,
			AppID:             entWorkflow.AppID.String(),
			AppIcon:           icon,
			AppName:           name,
			AppIconBackground: iconBackground,
			AppType:           entWorkflow.Type,
		}
	}
)

// PublishedReader reads tenant- and app-scoped published workflow versions.
type PublishedReader interface {
	// GetPublished returns ErrWorkflowNotFound for a missing row and ErrWorkflowVersionNotPublished for a draft.
	GetPublished(ctx context.Context, tenantID, appID, workflowID uuid.UUID) (*DifyWorkflow, error)
	// ListPublishedByIDs omits missing, draft, and out-of-scope rows.
	ListPublishedByIDs(ctx context.Context, tenantID, appID uuid.UUID, workflowIDs []uuid.UUID) ([]*DifyWorkflow, error)
	// ListPublishedByApp returns every published workflow version in the tenant-scoped app.
	ListPublishedByApp(ctx context.Context, tenantID, appID uuid.UUID) ([]*DifyWorkflow, error)
}

// WorkflowUsecase provides business logic for workflow operations.
type WorkflowUsecase interface {
	PublishedReader

	// ListByApp returns every workflow version in the tenant-scoped app, including the draft,
	// ordered by version descending.
	ListByApp(ctx context.Context, tenantID, appID uuid.UUID) ([]*DifyWorkflow, error)

	// ListWorkflowsByPluginId returns all workflows that use the specified plugin.
	// It searches for the plugin ID in workflow graph definitions and returns workflows
	// with their associated app/pipeline information. Missing apps or pipelines are skipped.
	ListWorkflowsByPluginId(ctx context.Context, tenantId string, pluginId string) ([]*DifyWorkflow, error)

	// ListVersionsByIDs returns the identity of the given workflow versions, and
	// nothing else. It skips the per-workflow app lookup the selector-based
	// queries do, so one page of deployments costs one query, and a version whose
	// app row is gone is still reported rather than silently dropped.
	ListVersionsByIDs(ctx context.Context, ids []uuid.UUID) ([]*DifyWorkflow, error)

	// GetWorkflowsByCredentialID returns workflows filtered by the provided selector.
	// Missing apps are skipped and logged, allowing partial results to be returned.
	GetWorkflowsByCredentialID(ctx context.Context, selector *DifyWorkflowSelector) ([]*DifyWorkflow, error)

	// CreateWorkflow creates a new workflow.
	// Currently not implemented - returns ErrNotImplemented.
	CreateWorkflow(ctx context.Context, workflow *DifyWorkflow) (*DifyWorkflow, error)

	// UpdateWorkflow updates an existing workflow.
	// Currently not implemented - returns ErrNotImplemented.
	UpdateWorkflow(ctx context.Context, workflow *DifyWorkflow) error

	// DeleteWorkflow deletes a workflow by ID.
	// Currently not implemented - returns ErrNotImplemented.
	DeleteWorkflow(ctx context.Context, id string) error
}

type workflowUsecase struct {
	client *dify_ent.Client
	logger *slog.Logger
}

func NewWorkflowUsecase(client data.DifyClient, logger *slog.Logger) WorkflowUsecase {
	return &workflowUsecase{client: client, logger: logger}
}

const (
	workflowVersionDraft       = "draft"
	publishedWorkflowBatchSize = 500
)

func (u *workflowUsecase) GetPublished(ctx context.Context, tenantID, appID, workflowID uuid.UUID) (*DifyWorkflow, error) {
	row, err := u.client.Workflow.Query().
		Where(
			workflow.ID(workflowID),
			workflow.TenantID(tenantID),
			workflow.AppID(appID),
		).
		Only(ctx)
	if data.IsNotFound(err) {
		return nil, ErrWorkflowNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("workflow: query published workflow: %w", err)
	}
	if row.Version == workflowVersionDraft {
		return nil, ErrWorkflowVersionNotPublished
	}
	return &DifyWorkflow{
		ID:                   row.ID.String(),
		CreatedAt:            row.CreatedAt,
		UpdatedAt:            row.UpdatedAt,
		AppID:                row.AppID.String(),
		AppType:              row.Type,
		Version:              row.Version,
		VersionNumber:        row.VersionNumber,
		MarkedName:           row.MarkedName,
		MarkedComment:        row.MarkedComment,
		EnvironmentVariables: row.EnvironmentVariables,
	}, nil
}

func (u *workflowUsecase) ListPublishedByIDs(
	ctx context.Context,
	tenantID, appID uuid.UUID,
	workflowIDs []uuid.UUID,
) ([]*DifyWorkflow, error) {
	if len(workflowIDs) == 0 {
		return nil, nil
	}
	items := make([]*DifyWorkflow, 0, len(workflowIDs))
	for start := 0; start < len(workflowIDs); start += publishedWorkflowBatchSize {
		end := min(start+publishedWorkflowBatchSize, len(workflowIDs))
		rows, err := u.client.Workflow.Query().
			Where(
				workflow.IDIn(workflowIDs[start:end]...),
				workflow.TenantID(tenantID),
				workflow.AppID(appID),
				workflow.VersionNEQ(workflowVersionDraft),
			).
			Select(workflow.FieldID, workflow.FieldAppID, workflow.FieldType).
			All(ctx)
		if err != nil {
			return nil, fmt.Errorf("workflow: list published workflows by ids: %w", err)
		}
		for _, row := range rows {
			items = append(items, &DifyWorkflow{
				ID:      row.ID.String(),
				AppID:   row.AppID.String(),
				AppType: row.Type,
			})
		}
	}
	return items, nil
}

func (u *workflowUsecase) ListPublishedByApp(
	ctx context.Context,
	tenantID, appID uuid.UUID,
) ([]*DifyWorkflow, error) {
	rows, err := u.client.Workflow.Query().
		Where(
			workflow.TenantID(tenantID),
			workflow.AppID(appID),
			workflow.VersionNEQ(workflowVersionDraft),
		).
		Select(workflow.FieldID, workflow.FieldAppID, workflow.FieldType).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("workflow: list published workflows by app: %w", err)
	}
	items := make([]*DifyWorkflow, 0, len(rows))
	for _, row := range rows {
		items = append(items, &DifyWorkflow{
			ID:      row.ID.String(),
			AppID:   row.AppID.String(),
			AppType: row.Type,
		})
	}
	return items, nil
}

func (u *workflowUsecase) ListByApp(
	ctx context.Context,
	tenantID, appID uuid.UUID,
) ([]*DifyWorkflow, error) {
	rows, err := u.client.Workflow.Query().
		Where(
			workflow.TenantID(tenantID),
			workflow.AppID(appID),
		).
		Select(
			workflow.FieldID,
			workflow.FieldVersion,
			workflow.FieldVersionNumber,
			workflow.FieldMarkedName,
			workflow.FieldMarkedComment,
			workflow.FieldCreatedAt,
			workflow.FieldCreatedBy,
		).
		Order(dify_ent.Desc(workflow.FieldVersion)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("workflow: list workflows by app: %w", err)
	}
	authors, err := u.workflowAuthors(ctx, rows)
	if err != nil {
		return nil, err
	}
	items := make([]*DifyWorkflow, 0, len(rows))
	for _, row := range rows {
		author := authors[row.CreatedBy]
		items = append(items, &DifyWorkflow{
			ID:             row.ID.String(),
			Version:        row.Version,
			VersionNumber:  row.VersionNumber,
			MarkedName:     row.MarkedName,
			MarkedComment:  row.MarkedComment,
			CreatedAt:      row.CreatedAt,
			CreatedByID:    row.CreatedBy.String(),
			CreatedByName:  author.name,
			CreatedByEmail: author.email,
		})
	}
	return items, nil
}

type workflowAuthor struct {
	name  string
	email string
}

// workflowAuthors resolves the accounts behind `created_by` in one extra query. An id
// missing from the result is a removed account; callers keep the id and lose the rest.
func (u *workflowUsecase) workflowAuthors(
	ctx context.Context,
	rows []*dify_ent.Workflow,
) (map[uuid.UUID]workflowAuthor, error) {
	ids := make([]uuid.UUID, 0, len(rows))
	seen := make(map[uuid.UUID]struct{}, len(rows))
	for _, row := range rows {
		if row.CreatedBy == uuid.Nil {
			continue
		}
		if _, ok := seen[row.CreatedBy]; ok {
			continue
		}
		seen[row.CreatedBy] = struct{}{}
		ids = append(ids, row.CreatedBy)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	accounts, err := u.client.DifyAccount.Query().
		Where(difyaccount.IDIn(ids...)).
		Select(difyaccount.FieldID, difyaccount.FieldName, difyaccount.FieldEmail).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("workflow: resolve workflow authors: %w", err)
	}
	authors := make(map[uuid.UUID]workflowAuthor, len(accounts))
	for _, account := range accounts {
		authors[account.ID] = workflowAuthor{name: account.Name, email: account.Email}
	}
	return authors, nil
}

func (u *workflowUsecase) CreateWorkflow(ctx context.Context, workflow *DifyWorkflow) (*DifyWorkflow, error) {
	return nil, ErrNotImplemented
}

func (u *workflowUsecase) DeleteWorkflow(ctx context.Context, id string) error {
	return ErrNotImplemented
}

func (u *workflowUsecase) UpdateWorkflow(ctx context.Context, workflow *DifyWorkflow) error {
	return ErrNotImplemented
}

func (u *workflowUsecase) ListWorkflowsByPluginId(
	ctx context.Context,
	tenantId string,
	pluginId string,
) ([]*DifyWorkflow, error) {
	candidates, err := u.client.Workflow.
		Query().
		Where(workflow.TenantID(uuid.MustParse(tenantId)), workflow.Or(
			workflow.GraphContains(fmt.Sprintf("%s\"", pluginId)),
			workflow.GraphContains(fmt.Sprintf("%s/", pluginId)),
		)).
		All(ctx)
	if err != nil {
		u.logger.Error("failed to list workflows by plugin id", "error", err)
		return nil, err
	}
	appIds := make(map[uuid.UUID]struct{})
	pipelineIds := make(map[uuid.UUID]struct{})
	ret := make([]*DifyWorkflow, 0, len(candidates))
	for _, candidate := range candidates {
		if _, ok := appIds[candidate.AppID]; ok {
			continue
		}
		if _, ok := pipelineIds[candidate.AppID]; ok {
			continue
		}
		switch candidate.Type {
		case TypePipeline:
			pipelineIds[candidate.AppID] = struct{}{}
			pipeline, err := u.client.Pipeline.Query().
				Where(pipeline.ID(candidate.AppID), pipeline.HasDatasets()).
				WithDatasets().First(ctx)
			if err != nil {
				if data.IsNotFound(err) {
					u.logger.Debug("pipeline not found, skipping", "app_id", candidate.AppID)
					continue
				}
				u.logger.Error("failed to get pipeline", "error", err)
				return nil, errors.Wrap(err, "failed to get pipeline")
			}
			ret = append(ret, convertWorkflowGraph(candidate, nil, pipeline))
		case TypeChat, TypeWorkflow:
			app, err := u.client.DifyApp.Query().Where(difyapp.ID(candidate.AppID)).First(ctx)
			if err != nil {
				if data.IsNotFound(err) {
					u.logger.Debug("app not found, skipping", "app_id", candidate.AppID)
					continue
				}
				u.logger.Error("failed to get app", "error", err)
				return nil, errors.Wrap(err, "failed to get app")
			}
			ret = append(ret, convertWorkflowGraph(candidate, app, nil))
			appIds[candidate.AppID] = struct{}{}
		}
	}

	return ret, nil
}

func (u *workflowUsecase) ListVersionsByIDs(ctx context.Context, ids []uuid.UUID) ([]*DifyWorkflow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := u.client.Workflow.Query().
		Where(workflow.IDIn(ids...)).
		Select(
			workflow.FieldID,
			workflow.FieldVersion,
			workflow.FieldVersionNumber,
			workflow.FieldMarkedName,
			workflow.FieldMarkedComment,
		).
		All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list workflow versions by ids")
	}
	versions := make([]*DifyWorkflow, 0, len(rows))
	for _, row := range rows {
		versions = append(versions, &DifyWorkflow{
			ID:            row.ID.String(),
			Version:       row.Version,
			VersionNumber: row.VersionNumber,
			MarkedName:    row.MarkedName,
			MarkedComment: row.MarkedComment,
		})
	}
	return versions, nil
}

func (u *workflowUsecase) GetWorkflowsByCredentialID(ctx context.Context, selector *DifyWorkflowSelector) ([]*DifyWorkflow, error) {
	predicates, err := u.buildSelector(selector)
	if err != nil {
		return nil, err
	}

	workflows, err := u.client.Workflow.Query().
		Where(predicates...).
		All(ctx)
	if err != nil {
		u.logger.Error("failed to get workflows by credential id", "error", err)
		return nil, errors.Wrap(err, "failed to get workflows by credential id")
	}

	return u.convertWorkflowsToBiz(ctx, workflows)
}

func (u *workflowUsecase) buildSelector(selector *DifyWorkflowSelector) ([]predicate.Workflow, error) {
	predicates := make([]predicate.Workflow, 0, 10)
	if selector == nil {
		return predicates, nil
	}

	if selector.TenantID != "" {
		uid, err := uuid.Parse(selector.TenantID)
		if err != nil {
			return nil, ErrInvalidID
		}
		predicates = append(predicates, workflow.TenantID(uid))
	}

	if selector.VersionNot != "" {
		predicates = append(predicates, workflow.VersionNEQ(selector.VersionNot))
	}

	if selector.CredentialID != "" {
		predicates = append(predicates, workflow.GraphContains(selector.CredentialID))
	}

	if len(selector.IDIn) > 0 {
		ids := make([]uuid.UUID, 0, len(selector.IDIn))
		for _, id := range selector.IDIn {
			uid, err := uuid.Parse(id)
			if err != nil {
				return nil, ErrInvalidID
			}
			ids = append(ids, uid)
		}
		predicates = append(predicates, workflow.IDIn(ids...))
	}

	return predicates, nil
}

func (u *workflowUsecase) convertWorkflowsToBiz(ctx context.Context, workflows []*dify_ent.Workflow) ([]*DifyWorkflow, error) {
	result := make([]*DifyWorkflow, 0, len(workflows))
	for _, wf := range workflows {
		app, err := u.client.DifyApp.Query().
			Where(difyapp.ID(wf.AppID)).
			First(ctx)
		if err != nil {
			if data.IsNotFound(err) {
				u.logger.Debug("app not found for workflow, skipping", "workflow_id", wf.ID, "app_id", wf.AppID)
				continue
			}
			u.logger.Error("failed to get app for workflow", "error", err, "workflow_id", wf.ID, "app_id", wf.AppID)
			return nil, errors.Wrap(err, "failed to get app for workflow")
		}

		result = append(result, &DifyWorkflow{
			ID:                wf.ID.String(),
			CreatedAt:         wf.CreatedAt,
			UpdatedAt:         wf.UpdatedAt,
			AppID:             wf.AppID.String(),
			AppIcon:           app.Icon,
			AppName:           app.Name,
			AppIconBackground: app.IconBackground,
			AppType:           wf.Type,
		})
	}
	return result, nil
}
