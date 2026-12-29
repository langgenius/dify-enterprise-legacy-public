package service

import (
	"context"

	"github.com/google/uuid"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
)

type dashboardWorkflowVersionCatalog struct {
	published map[string]*workflow.DifyWorkflow
}

func newDashboardWorkflowVersionCatalog(
	ctx context.Context,
	workflows workflow.WorkflowUsecase,
	ids []uuid.UUID,
) (dashboardWorkflowVersionCatalog, error) {
	catalog := dashboardWorkflowVersionCatalog{published: make(map[string]*workflow.DifyWorkflow)}
	if len(ids) == 0 {
		return catalog, nil
	}
	versions, err := workflows.ListVersionsByIDs(ctx, ids)
	if err != nil {
		return dashboardWorkflowVersionCatalog{}, err
	}
	for _, version := range versions {
		catalog.published[version.ID] = version
	}
	return catalog, nil
}

func dashboardServingWorkflowVersionToProto(
	revision *biz.DeploymentRevision,
	operation *biz.DeploymentOperation,
	versions dashboardWorkflowVersionCatalog,
) *v1.WorkflowVersion {
	if revision == nil || revision.IsUndeploy() {
		return nil
	}
	return dashboardWorkflowVersionToProto(
		revision.Target.SourceVersionID,
		versions,
		dashboardWorkflowVersionSnapshotFromOperation(operation),
	)
}

type dashboardWorkflowVersionSnapshot struct {
	Version    string
	MarkedName string
	Number     *int32
	DSLHash    string
}

func dashboardWorkflowVersionToProto(
	sourceVersionID uuid.UUID,
	catalog dashboardWorkflowVersionCatalog,
	snapshot dashboardWorkflowVersionSnapshot,
) *v1.WorkflowVersion {
	out := &v1.WorkflowVersion{
		Id:            sourceVersionID.String(),
		Version:       snapshot.Version,
		MarkedName:    snapshot.MarkedName,
		VersionNumber: snapshot.Number,
		DslHash:       snapshot.DSLHash,
	}
	published, ok := catalog.published[sourceVersionID.String()]
	if !ok {
		return out
	}
	out.Version = published.Version
	out.MarkedName = published.MarkedName
	out.MarkedComment = published.MarkedComment
	if published.VersionNumber != nil {
		out.VersionNumber = published.VersionNumber
	}
	out.CreatedAt = unixSeconds(published.CreatedAt)
	out.CreatedBy = &v1.SimpleAccount{
		Id:    published.CreatedByID,
		Name:  published.CreatedByName,
		Email: published.CreatedByEmail,
	}
	return out
}

func dashboardWorkflowVersionSnapshotFromOperation(
	operation *biz.DeploymentOperation,
) dashboardWorkflowVersionSnapshot {
	if operation == nil {
		return dashboardWorkflowVersionSnapshot{}
	}
	return dashboardWorkflowVersionSnapshot{
		Version:    stringValue(operation.SourceVersion),
		MarkedName: stringValue(operation.SourceVersionName),
		Number:     operation.SourceVersionNumber,
		DSLHash:    stringValue(operation.SourceDSLHash),
	}
}
