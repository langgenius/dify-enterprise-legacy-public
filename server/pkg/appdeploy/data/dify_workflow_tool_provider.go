package data

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/toolworkflowprovider"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/workflow"
)

const workflowVersionDraft = "draft"

type difyWorkflowToolProviderRepo struct {
	client *difyent.Client
}

func NewDifyWorkflowToolProviderRepo(client basedata.DifyClient) biz.WorkflowToolProviderRepo {
	return &difyWorkflowToolProviderRepo{client: (*difyent.Client)(client)}
}

func (r *difyWorkflowToolProviderRepo) Resolve(
	ctx context.Context,
	tenantID, providerID uuid.UUID,
) (*biz.WorkflowToolProvider, error) {
	row, err := r.client.ToolWorkflowProvider.Query().
		Where(
			toolworkflowprovider.ID(providerID),
			toolworkflowprovider.TenantID(tenantID),
		).
		Only(ctx)
	if difyent.IsNotFound(err) {
		return nil, biz.ErrWorkflowToolProviderNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get dify workflow tool provider: %w", err)
	}
	parameters, err := workflowToolParameterNames(row.ParameterConfiguration)
	if err != nil {
		return nil, err
	}
	published, err := r.boundWorkflow(ctx, tenantID, row.AppID, row.Version)
	if err != nil {
		return nil, err
	}
	return &biz.WorkflowToolProvider{
		AppID:          row.AppID,
		WorkflowID:     published.ID,
		Version:        published.Version,
		SourceType:     published.Type,
		ParameterNames: parameters,
	}, nil
}

// boundWorkflow resolves the version a provider is bound to. Dify reads an
// empty binding as the most recent published version, so it is resolved to a
// concrete row here and frozen into the artifact rather than re-read per run.
func (r *difyWorkflowToolProviderRepo) boundWorkflow(
	ctx context.Context,
	tenantID, appID uuid.UUID,
	version string,
) (*difyent.Workflow, error) {
	query := r.client.Workflow.Query().Where(
		workflow.TenantID(tenantID),
		workflow.AppID(appID),
		workflow.VersionNEQ(workflowVersionDraft),
	)
	if version != "" {
		query = query.Where(workflow.Version(version))
	} else {
		query = query.Order(difyent.Desc(workflow.FieldCreatedAt))
	}
	row, err := query.Select(workflow.FieldID, workflow.FieldVersion, workflow.FieldType).First(ctx)
	if difyent.IsNotFound(err) {
		return nil, biz.ErrWorkflowToolVersionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get dify workflow bound to a workflow tool: %w", err)
	}
	return row, nil
}

type workflowToolParameter struct {
	Name string `json:"name"`
}

func workflowToolParameterNames(configuration string) ([]string, error) {
	trimmed := strings.TrimSpace(configuration)
	if trimmed == "" {
		return nil, nil
	}
	var parameters []workflowToolParameter
	if err := json.Unmarshal([]byte(trimmed), &parameters); err != nil {
		return nil, fmt.Errorf("parse dify workflow tool parameter configuration: %w", err)
	}
	names := make([]string, 0, len(parameters))
	for _, parameter := range parameters {
		names = append(names, parameter.Name)
	}
	return names, nil
}
