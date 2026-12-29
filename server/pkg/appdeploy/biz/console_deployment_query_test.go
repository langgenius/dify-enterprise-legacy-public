package biz

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
)

func TestConsoleDeploymentStateResolvesLiveAndSnapshotWorkflowVersions(t *testing.T) {
	currentVersionID := uuid.New()
	latestVersionID := uuid.New()
	missingVersionID := uuid.New()
	currentNumber := int32(7)
	latestNumber := int32(9)
	deployedAt := time.Date(2026, time.August, 1, 12, 0, 0, 0, time.UTC)
	currentRevision := &DeploymentRevision{
		ID: uuid.New(), Target: &DeploymentTarget{SourceVersionID: currentVersionID}, FinalizedAt: &deployedAt,
	}
	state := DeploymentState{
		Projection:      DeploymentProjection{Status: appdeploy.DeploymentStatusRunning},
		ServingRevision: currentRevision,
		ServingOperation: &DeploymentOperation{
			SourceVersion: new("snapshot-current"), SourceVersionName: new("old name"),
			SourceVersionNumber: &currentNumber, SourceDSLHash: new("sha256:current"),
		},
		LatestOperation: &DeploymentOperation{
			ID: uuid.New(), Type: DeploymentOperationTypeDeploy, Status: DeploymentOperationStatusDeploying,
			SourceVersionID: latestVersionID, SourceVersion: new("snapshot-latest"),
			SourceVersionName: new("old latest"), SourceVersionNumber: &latestNumber,
		},
	}
	versions := newConsoleWorkflowVersionCatalog([]*workflow.DifyWorkflow{
		{ID: latestVersionID.String(), Version: "2026-08-02", MarkedName: "latest", VersionNumber: &latestNumber},
		{
			ID: currentVersionID.String(), Version: "2026-08-01", MarkedName: "current", MarkedComment: "live comment",
			VersionNumber: &currentNumber, CreatedAt: deployedAt, CreatedByID: "creator", CreatedByName: "Ming", CreatedByEmail: "ming@example.com",
		},
	})

	projection := consoleDeploymentState(state, versions, appdeploy.InstanceStateRunning)
	require.Equal(t, appdeploy.InstanceStateRunning, projection.RuntimeState)
	require.Equal(t, "current", projection.CurrentVersion.MarkedName)
	require.Equal(t, "live comment", projection.CurrentVersion.MarkedComment)
	require.Equal(t, currentNumber, *projection.CurrentVersion.VersionNumber)
	require.Equal(t, uint32(1), *projection.VersionsBehind)
	require.Equal(t, "creator", projection.CurrentVersion.CreatedBy.ID)
	require.Equal(t, "latest", projection.LatestOperation.TargetVersion.MarkedName)

	snapshot := resolveConsoleWorkflowVersion(
		missingVersionID,
		versions,
		consoleWorkflowVersionSnapshot{Version: "snapshot", MarkedName: "frozen", Number: &currentNumber, DSLHash: "sha256:frozen"},
	)
	require.Equal(t, "snapshot", snapshot.Version)
	require.Equal(t, "frozen", snapshot.MarkedName)
	require.Equal(t, currentNumber, *snapshot.VersionNumber)
	require.Equal(t, "sha256:frozen", snapshot.DSLHash)
	require.Nil(t, snapshot.CreatedBy)
}

// The instance state stopped carrying deploy failures, so what keeps a failed
// first deploy on the console is the operation beside it. Everything else about
// which rows are shown is unchanged.
func TestConsoleDeploymentStateKeepsFailedDeploymentVisibilityRules(t *testing.T) {
	failedDeploy := &DeploymentOperation{
		Type: DeploymentOperationTypeDeploy, Status: DeploymentOperationStatusFailed,
	}
	failedUndeploy := &DeploymentOperation{
		Type: DeploymentOperationTypeUndeploy, Status: DeploymentOperationStatusFailed,
	}
	tests := map[string]struct {
		instanceState   appdeploy.InstanceState
		latestOperation *DeploymentOperation
		visible         bool
	}{
		"initial deploy failure": {
			instanceState:   appdeploy.InstanceStateUndeployed,
			latestOperation: failedDeploy,
			visible:         true,
		},
		"upgrade failure keeps running version": {
			instanceState:   appdeploy.InstanceStateRunning,
			latestOperation: failedDeploy,
			visible:         true,
		},
		"failed undeploy remains undeployed": {
			instanceState:   appdeploy.InstanceStateUndeployed,
			latestOperation: failedUndeploy,
		},
		"a silent runner keeps the row": {
			instanceState:   appdeploy.InstanceStateUnknown,
			latestOperation: nil,
			visible:         true,
		},
		"a stopping retirement keeps the row": {
			instanceState: appdeploy.InstanceStateStopping,
			visible:       true,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.visible, consoleDeploymentVisible(test.instanceState, test.latestOperation))
		})
	}
}

type instanceStateRunnerRepo struct {
	RunnerRepo
	runners []*Runner
}

type instanceStateRetirementRepo struct {
	RevisionRetirementRepo
	pending   []uuid.UUID
	requested []uuid.UUID
	calls     int
}

func (r *instanceStateRetirementRepo) ListPendingDeploymentIDs(
	_ context.Context,
	deploymentIDs []uuid.UUID,
) ([]uuid.UUID, error) {
	r.calls++
	r.requested = append(r.requested, deploymentIDs...)
	return r.pending, nil
}

func (r *instanceStateRunnerRepo) ListByOwners(
	_ context.Context,
	ownerType RunnerOwnerType,
	ownerIDs []uuid.UUID,
) ([]*Runner, error) {
	owners := make(map[uuid.UUID]struct{}, len(ownerIDs))
	for _, id := range ownerIDs {
		owners[id] = struct{}{}
	}
	var runners []*Runner
	for _, runner := range r.runners {
		if runner.OwnerType != ownerType {
			continue
		}
		if _, ok := owners[runner.OwnerID]; ok {
			runners = append(runners, runner)
		}
	}
	return runners, nil
}

func TestInstanceStateResolverReadsPendingRetirementsInOneBatch(t *testing.T) {
	environmentID := uuid.New()
	pendingID := uuid.New()
	notPendingID := uuid.New()
	states := []DeploymentState{
		{Deployment: &Deployment{ID: pendingID, EnvironmentID: environmentID, ServingAssignmentRevision: 2}},
		{Deployment: &Deployment{ID: notPendingID, EnvironmentID: environmentID}},
	}
	retirements := &instanceStateRetirementRepo{pending: []uuid.UUID{pendingID}}
	runners := &instanceStateRunnerRepo{runners: []*Runner{{
		OwnerType:                 RunnerOwnerTypeEnvironment,
		OwnerID:                   environmentID,
		LastConnectedAt:           new(timeNow().Add(-10 * time.Second)),
		AppliedAssignmentRevision: 1,
	}}}
	resolver := NewInstanceStateResolver(runners, retirements, DefaultInstanceStateThresholds())

	got, err := resolver.Resolve(t.Context(), states, []*Environment{{
		ID: environmentID, Mode: appdeploy.EnvironmentModeShared,
	}})

	require.NoError(t, err)
	require.Equal(t, 1, retirements.calls)
	require.ElementsMatch(t, []uuid.UUID{pendingID, notPendingID}, retirements.requested)
	require.Equal(t, appdeploy.InstanceStateStopping, got[pendingID])
	require.Equal(t, appdeploy.InstanceStateUndeployed, got[notPendingID])
}

func TestInstanceStateResolverReadsTheRunnerHoldingTheDeployment(t *testing.T) {
	environmentID := uuid.New()
	servingRevisionID := uuid.New()
	deployment := &Deployment{
		ID:                        uuid.New(),
		EnvironmentID:             environmentID,
		ServingRevisionID:         &servingRevisionID,
		Admission:                 AdmissionStateOpen,
		ServingAssignmentRevision: 7,
	}
	now := timeNow()
	finalizedAt := now.Add(-time.Hour)
	state := DeploymentState{
		Deployment:      deployment,
		Projection:      DeploymentProjection{Status: appdeploy.DeploymentStatusRunning},
		ServingRevision: &DeploymentRevision{ID: servingRevisionID, FinalizedAt: &finalizedAt},
	}
	resolver := NewInstanceStateResolver(&instanceStateRunnerRepo{runners: []*Runner{
		{
			OwnerType:                 RunnerOwnerTypeEnvironment,
			OwnerID:                   environmentID,
			LastConnectedAt:           new(now.Add(-10 * time.Second)),
			AppliedAssignmentRevision: 7,
		},
		{
			OwnerType:                 RunnerOwnerTypeDeployment,
			OwnerID:                   deployment.ID,
			LastConnectedAt:           new(now.Add(-10 * time.Second)),
			AppliedAssignmentRevision: 2,
		},
	}}, &instanceStateRetirementRepo{}, DefaultInstanceStateThresholds())
	tests := map[string]struct {
		mode appdeploy.EnvironmentMode
		want appdeploy.InstanceState
	}{
		"shared environment uses environment runner": {
			mode: appdeploy.EnvironmentModeShared,
			want: appdeploy.InstanceStateRunning,
		},
		"isolated environment uses deployment runner": {
			mode: appdeploy.EnvironmentModeIsolated,
			want: appdeploy.InstanceStateStarting,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			states, err := resolver.Resolve(t.Context(), []DeploymentState{state}, []*Environment{{
				ID: environmentID, Mode: test.mode,
			}})
			require.NoError(t, err)
			require.Equal(t, test.want, states[deployment.ID])
		})
	}
}

func TestConsoleInstanceProjectionReadsTheServingReportForTheServingRevisionOnly(t *testing.T) {
	environmentID := uuid.New()
	servingRevisionID := uuid.New()
	deployment := &Deployment{
		ID:                        uuid.New(),
		EnvironmentID:             environmentID,
		ServingRevisionID:         &servingRevisionID,
		Admission:                 AdmissionStateOpen,
		ServingAssignmentRevision: 7,
		ServingReport: &DeploymentServingObservation{
			RevisionID:   servingRevisionID,
			Residency:    RevisionResidencyFailed,
			FailureStage: "graphon_load",
		},
	}
	finalizedAt := time.Date(2026, time.August, 21, 8, 0, 0, 0, time.UTC)
	now := finalizedAt.Add(time.Hour)
	state := DeploymentState{
		Deployment:      deployment,
		ServingRevision: &DeploymentRevision{ID: servingRevisionID, FinalizedAt: &finalizedAt},
	}
	observations := map[runnerOwner]*runnerObservation{
		{Type: RunnerOwnerTypeEnvironment, ID: environmentID}: {
			LastReconcileAt:           new(now.Add(-10 * time.Second)),
			AppliedAssignmentRevision: 7,
		},
	}
	thresholds := DefaultInstanceStateThresholds()
	shared := &Environment{ID: environmentID, Mode: appdeploy.EnvironmentModeShared}
	resolver := NewInstanceStateResolver(nil, nil, thresholds)

	require.Equal(
		t,
		appdeploy.InstanceStateError,
		resolver.project(state, shared, observations, false, now).state(),
	)

	deployment.ServingReport.RevisionID = uuid.New()
	require.Equal(
		t,
		appdeploy.InstanceStateRunning,
		resolver.project(state, shared, observations, false, now).state(),
	)
}

func TestConsoleInstanceProjectionReadsTheCandidateAction(t *testing.T) {
	deployment := &Deployment{ID: uuid.New(), EnvironmentID: uuid.New(), Admission: AdmissionStateOpen}
	now := time.Date(2026, time.August, 21, 8, 0, 0, 0, time.UTC)
	resolver := NewInstanceStateResolver(nil, nil, DefaultInstanceStateThresholds())
	deploying := DeploymentState{
		Deployment: deployment,
		Projection: DeploymentProjection{Candidate: &RevisionProjection{HasTarget: true}},
	}
	require.Equal(
		t,
		appdeploy.InstanceStateStarting,
		resolver.project(deploying, &Environment{Mode: appdeploy.EnvironmentModeShared}, nil, false, now).state(),
	)

	undeploying := DeploymentState{
		Deployment: deployment,
		Projection: DeploymentProjection{Candidate: &RevisionProjection{}},
	}
	require.Equal(
		t,
		appdeploy.InstanceStateStopping,
		resolver.project(undeploying, &Environment{Mode: appdeploy.EnvironmentModeShared}, nil, false, now).state(),
	)
}

func TestConsoleDeploymentStateExcludesDraftFromLagAndOmitsMissingEnvironment(t *testing.T) {
	sourceVersionID := uuid.New()
	state := DeploymentState{
		Deployment: &Deployment{ID: uuid.New(), EnvironmentID: uuid.New()},
		Projection: DeploymentProjection{Status: appdeploy.DeploymentStatusRunning},
		ServingRevision: &DeploymentRevision{
			Target: &DeploymentTarget{SourceVersionID: sourceVersionID},
		},
	}
	versions := newConsoleWorkflowVersionCatalog([]*workflow.DifyWorkflow{{
		ID: sourceVersionID.String(), Version: consoleDraftWorkflowVersion,
	}})
	projection := consoleDeploymentState(state, versions, appdeploy.InstanceStateRunning)
	require.Nil(t, projection.VersionsBehind)
	require.Equal(t, sourceVersionID, projection.CurrentVersion.ID)
	require.Empty(t, consoleEnvironmentDeploymentItems(
		[]DeploymentState{state},
		nil,
		nil,
		versions,
		map[uuid.UUID]appdeploy.InstanceState{state.Deployment.ID: appdeploy.InstanceStateRunning},
	))
}
