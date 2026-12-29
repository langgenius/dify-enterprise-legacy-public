package data

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	difyworkflow "github.com/langgenius/dify-enterprise/pkg/data/dify/ent/workflow"
)

// draftWorkflowVersion is the version string Dify gives the editable copy of a
// workflow. Every other value is the publish timestamp, so ordering the column
// orders the published history and the draft always sorts past its end.
const draftWorkflowVersion = "draft"

type sourceVersionBacklogReader struct {
	client *difyent.Client
}

func NewSourceVersionBacklogRepo(client basedata.DifyClient) biz.SourceVersionBacklogRepo {
	return &sourceVersionBacklogReader{client: (*difyent.Client)(client)}
}

func (r *sourceVersionBacklogReader) CountNewerPublished(
	ctx context.Context,
	sourceVersionIDs []uuid.UUID,
) (map[uuid.UUID]int32, error) {
	behind := map[uuid.UUID]int32{}
	if len(sourceVersionIDs) == 0 {
		return behind, nil
	}
	served, err := r.client.Workflow.Query().
		Where(difyworkflow.IDIn(sourceVersionIDs...)).
		Select(
			difyworkflow.FieldID,
			difyworkflow.FieldTenantID,
			difyworkflow.FieldAppID,
			difyworkflow.FieldVersion,
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("count newer published versions: read served versions: %w", err)
	}
	appIDs := make([]uuid.UUID, 0, len(served))
	oldestServed := ""
	for _, version := range served {
		appIDs = append(appIDs, version.AppID)
		if oldestServed == "" || version.Version < oldestServed {
			oldestServed = version.Version
		}
	}
	// Anything not newer than the oldest version on the page cannot be newer
	// than any of them, so the publish history is read from that edge forward
	// rather than in full.
	published, err := r.client.Workflow.Query().
		Where(
			difyworkflow.AppIDIn(uniqueUUIDs(appIDs)...),
			difyworkflow.VersionGT(oldestServed),
			difyworkflow.VersionNEQ(draftWorkflowVersion),
		).
		Select(difyworkflow.FieldAppID, difyworkflow.FieldVersion).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("count newer published versions: read publish history: %w", err)
	}
	newerByApp := make(map[uuid.UUID][]string, len(appIDs))
	for _, row := range published {
		newerByApp[row.AppID] = append(newerByApp[row.AppID], row.Version)
	}
	for _, version := range served {
		newer := int32(0)
		for _, candidate := range newerByApp[version.AppID] {
			if candidate > version.Version {
				newer++
			}
		}
		behind[version.ID] = newer
	}
	return behind, nil
}
