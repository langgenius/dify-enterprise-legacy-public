package biz

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// AppRunnerLogVersion is what a run's workflow version is called.
// The version string a workflow carries is a timestamp, so a reader is given
// the name and number a console renders from instead.
type AppRunnerLogVersion struct {
	ID            uuid.UUID
	MarkedName    string
	VersionNumber *int32
}

// AppRunnerLogVersionReader resolves a page of runs in two batched
// reads: a run names the revision it served, the revision names the operation
// that created it, and only the operation kept the version's identity.
type AppRunnerLogVersionReader struct {
	revisions  DeploymentRevisionRepo
	operations DeploymentOperationRepo
}

func NewAppRunnerLogVersionReader(
	revisions DeploymentRevisionRepo,
	operations DeploymentOperationRepo,
) *AppRunnerLogVersionReader {
	return &AppRunnerLogVersionReader{revisions: revisions, operations: operations}
}

// Versions is keyed by the revision id as the run recorded it. A run whose
// revision or operation is gone is absent rather than zeroed, so the caller
// can tell "no version" from "version zero".
func (r *AppRunnerLogVersionReader) Versions(
	ctx context.Context,
	rows []*AppRunnerLogEntry,
) (map[string]AppRunnerLogVersion, error) {
	versions := map[string]AppRunnerLogVersion{}
	if len(rows) == 0 {
		return versions, nil
	}

	revisionIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		revisionIDs = append(revisionIDs, row.RevisionID)
	}
	revisions, err := r.revisions.ListByIDs(ctx, dedupAppRunnerLogIDs(revisionIDs))
	if err != nil {
		return versions, fmt.Errorf("app runner log versions: read revisions: %w", err)
	}
	operationIDs := make([]uuid.UUID, 0, len(revisions))
	for _, revision := range revisions {
		operationIDs = append(operationIDs, revision.OperationID)
	}
	operations, err := r.operations.ListByIDs(ctx, operationIDs)
	if err != nil {
		return versions, fmt.Errorf("app runner log versions: read operations: %w", err)
	}
	for _, revision := range revisions {
		operation, ok := operations[revision.OperationID]
		if !ok {
			continue
		}
		versions[revision.ID.String()] = AppRunnerLogVersion{
			ID:            operation.SourceVersionID,
			MarkedName:    consoleStringValue(operation.SourceVersionName),
			VersionNumber: operation.SourceVersionNumber,
		}
	}
	return versions, nil
}
