package apprunner

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/apprunner/telemetry"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
	"github.com/stretchr/testify/require"
)

func TestDeploymentRegistryRejectsStaleGeneration(t *testing.T) {
	registry := newTestDeploymentRegistry()
	coordinates := deploymentCoordinates{tenantID: "tenant-1", appID: "app-1", environmentID: "environment-1"}
	require.NoError(t, applyDeployment(registry, "deployment-1", coordinates, 2, "revision-2", ""))
	_, err := applyAssignmentSet(registry, deploymentState{
		deploymentID:      "deployment-1",
		coordinates:       coordinates,
		controlGeneration: 1,
		serving:           revisionAssignment{revisionID: "revision-1", generation: 1},
	})
	require.ErrorIs(t, err, errStaleDeploymentState)
}

func TestDeploymentRegistryCreatesAndLoadsServingAndPreparingRevisions(t *testing.T) {
	registry := newTestDeploymentRegistry()
	coordinates := deploymentCoordinates{tenantID: "tenant-1", appID: "app-1", environmentID: "environment-1"}
	changes, err := registry.ApplyAssignments([]deploymentState{{
		deploymentID:      "deployment-1",
		coordinates:       coordinates,
		controlGeneration: 1,
		serving:           revisionAssignment{revisionID: "revision-1", generation: 1},
		preparing:         revisionAssignment{revisionID: "revision-2", generation: 1},
	}})
	require.NoError(t, err)
	require.Len(t, changes.Loads, 2)
	require.Equal(t, "revision-1", changes.Loads[0].revision.RevisionID)
	require.Equal(t, "revision-2", changes.Loads[1].revision.RevisionID)
	require.Empty(t, changes.Unloads)
	state, ok := registry.revisionDebugState("deployment-1", "revision-1")
	require.True(t, ok)
	_, ok = registry.revisionDebugState("deployment-1", "revision-2")
	require.True(t, ok)
	require.Equal(t, RevisionPending, state.State)
}

func TestDeploymentRegistryRejectsLoadedCommitAfterGenerationChanges(t *testing.T) {
	registry := newTestDeploymentRegistry()
	coordinates := deploymentCoordinates{tenantID: "tenant-1"}
	require.NoError(t, applyDeployment(registry, "deployment-1", coordinates, 1, "", "revision-1"))
	require.NoError(t, applyDeployment(registry, "deployment-1", coordinates, 2, "revision-2", ""))
	require.ErrorIs(t, registry.CommitLoaded("deployment-1", "revision-1", 1, PreparedRevision{}), errObsoleteLoad)
}

func TestDeploymentRegistryBeginLoadSkipsReadyRevision(t *testing.T) {
	registry := newTestDeploymentRegistry()
	coordinates := deploymentCoordinates{tenantID: "tenant-1"}
	require.NoError(t, applyDeployment(registry, "deployment-1", coordinates, 2, "revision-1", ""))
	shouldLoad, err := registry.BeginLoad("deployment-1", "revision-1", 2)
	require.NoError(t, err)
	require.True(t, shouldLoad)
	require.NoError(t, registry.CommitLoaded("deployment-1", "revision-1", 2, PreparedRevision{}))
	shouldLoad, err = registry.BeginLoad("deployment-1", "revision-1", 2)
	require.NoError(t, err)
	require.False(t, shouldLoad)
}

func TestDeploymentRegistryStateCounts(t *testing.T) {
	registry := newTestDeploymentRegistry()
	entry := func(state RevisionState) *deploymentEntry {
		return &deploymentEntry{
			serving:   revisionAssignment{revisionID: "revision", generation: 1},
			revisions: map[string]*revisionEntry{"revision": {state: state}},
		}
	}
	registry.deployments = map[string]*deploymentEntry{
		"ready":   entry(RevisionReady),
		"loading": entry(RevisionLoading),
		"pending": entry(RevisionPending),
		"failed":  entry(RevisionFailed),
		"unknown": entry("unknown"),
	}

	require.Equal(t, telemetry.DeploymentStateCounts{
		Assigned: 5,
		Ready:    1,
		Loading:  1,
		Pending:  1,
		Failed:   1,
	}, registry.StateCounts())
}

func TestDeploymentRegistryRejectedSetLeavesEarlierDeploymentServing(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	healthy := deploymentState{
		deploymentID:      target.DeploymentID,
		coordinates:       deploymentCoordinates{tenantID: target.TenantID, appID: target.AppID, environmentID: target.EnvironmentID},
		controlGeneration: 2,
		serving:           revisionAssignment{revisionID: "revision-2", generation: 2},
	}
	conflicting := deploymentState{
		deploymentID:      "deployment-2",
		coordinates:       deploymentCoordinates{tenantID: "tenant-2"},
		controlGeneration: 1,
		serving:           revisionAssignment{revisionID: "revision-2", generation: 1},
	}

	_, err := applyAssignmentSet(registry, healthy, conflicting)

	require.ErrorIs(t, err, errRevisionOwnedByAnotherDeployment)
	require.True(t, revisionReady(registry, target.DeploymentID, target.RevisionID))
	servingRevisionID, _, ok := deploymentActiveRevisionIDs(registry, target.DeploymentID)
	require.True(t, ok)
	require.Equal(t, target.RevisionID, servingRevisionID)
	require.Equal(t, []string{target.DeploymentID}, registry.deploymentIDs())
}

func TestRunnerUnloadsRetiredServingRevisionImmediately(t *testing.T) {
	cfg := testRunnerConfig(t)
	debugRunner, err := NewDebugRunner(cfg, testRunnerLogger())
	require.NoError(t, err)
	runner := debugRunner.Runner
	now := time.Date(2026, 7, 31, 10, 0, 0, 0, time.UTC)
	coordinates := deploymentCoordinates{tenantID: "tenant-1"}
	require.NoError(t, applyRunnerAssignments(runner, deploymentState{
		deploymentID:      "deployment-1",
		coordinates:       coordinates,
		controlGeneration: 1,
		serving:           revisionAssignment{revisionID: "revision-1", generation: 1},
	}))
	require.NoError(t, runner.registry.CommitLoaded("deployment-1", "revision-1", 1, PreparedRevision{
		DSLPath: filepath.Join(cfg.GetDslCache().GetDir(), "revision-1", "main.yaml"),
	}))
	runner.runSecrets.reset("revision-1").Store(&worker.RunSecrets{ExpiresAt: now.Add(time.Hour)})
	require.NoError(t, applyRunnerAssignments(runner, deploymentState{
		deploymentID:      "deployment-1",
		coordinates:       coordinates,
		controlGeneration: 2,
		retirements:       []retirementState{testRetirement("revision-1", 1)},
	}))
	_, ok := runner.registry.revisionDebugState("deployment-1", "revision-1")
	require.False(t, ok)
	_, err = runner.runSecrets.load("revision-1")
	require.ErrorIs(t, err, errRunSecretsUnavailable)
}

func TestDeploymentRegistryRetirementImmediatelyClaimsActiveRun(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	runContext, cancel := context.WithCancelCause(t.Context())
	run, err := registry.OpenRun(target, "task-1", cancel)
	require.NoError(t, err)
	t.Cleanup(run.Close)

	unloads, err := applyAssignmentSet(registry, retiredDeploymentState(target, 2))
	require.NoError(t, err)
	require.Len(t, unloads, 1)
	require.Equal(t, "retirement-"+target.RevisionID, unloads[0].retirementID)
	require.Equal(t, RevisionUnloading, revisionStateOf(registry, target.DeploymentID, target.RevisionID))
	require.NoError(t, runContext.Err())
	unloads[0].cancels[0](errRevisionRetired)
	require.ErrorIs(t, context.Cause(runContext), errRevisionRetired)
	run.Close()
	select {
	case <-unloads[0].quiesced:
	default:
		t.Fatal("retirement did not quiesce after its final run closed")
	}
}

func TestDeploymentRegistryRejectsRetirementWithoutAssignmentGeneration(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	retirement := testRetirement(target.RevisionID, 0)

	_, err := applyAssignmentSet(registry, deploymentState{
		deploymentID:      target.DeploymentID,
		coordinates:       target.coordinates(),
		controlGeneration: 2,
		retirements:       []retirementState{retirement},
	})

	require.ErrorIs(t, err, errInvalidDeploymentState)
	require.True(t, revisionReady(registry, target.DeploymentID, target.RevisionID))
}

func TestDeploymentRegistryMissingRetiredRevisionIsSkipped(t *testing.T) {
	registry := newTestDeploymentRegistry()
	changes, err := registry.ApplyAssignments([]deploymentState{{
		deploymentID:      "deployment-1",
		coordinates:       deploymentCoordinates{tenantID: "tenant-1"},
		controlGeneration: 2,
		retirements:       []retirementState{testRetirement("revision-1", 1)},
	}})

	require.NoError(t, err)
	require.Empty(t, changes.Loads)
	require.Empty(t, changes.Unloads)
	_, present := registry.revisionDebugState("deployment-1", "revision-1")
	require.False(t, present)
}

func TestDeploymentRegistryRetirementMatchesExactAssignmentGeneration(t *testing.T) {
	registry := newTestDeploymentRegistry()
	now := time.Now().UTC()
	coordinates := deploymentCoordinates{tenantID: "tenant-1", appID: "app-1", environmentID: "environment-1"}
	require.NoError(t, applyDeployment(registry, "deployment-1", coordinates, 2, "revision-old", ""))
	require.NoError(t, registry.CommitLoaded("deployment-1", "revision-old", 2, PreparedRevision{}))
	_, err := applyAssignmentSet(registry, deploymentState{
		deploymentID: "deployment-1", coordinates: coordinates, controlGeneration: 5,
		serving: revisionAssignment{revisionID: "revision-new", generation: 5},
		retirements: []retirementState{{
			retirementID: "retirement-1", revisionID: "revision-old", assignmentGeneration: 2,
		}},
	})
	require.NoError(t, err)

	target := WorkflowTarget{
		TenantID: coordinates.tenantID, AppID: coordinates.appID, EnvironmentID: coordinates.environmentID,
		DeploymentID: "deployment-1", RevisionID: "revision-old", Generation: 2,
		RequestExpiresAt: now.Add(time.Minute),
	}
	_, openErr := registry.OpenRun(target, "task-2", func(error) {})
	require.ErrorIs(t, openErr, errRevisionNotServing)

	for _, generation := range []int64{1, 3} {
		target := WorkflowTarget{
			TenantID: coordinates.tenantID, AppID: coordinates.appID, EnvironmentID: coordinates.environmentID,
			DeploymentID: "deployment-1", RevisionID: "revision-old", Generation: generation,
			RequestExpiresAt: now.Add(time.Minute),
		}
		_, openErr := registry.OpenRun(target, "task-"+strconv.FormatInt(generation, 10), func(error) {})
		require.ErrorIs(t, openErr, errRevisionNotServing)
	}
}

func TestDeploymentRegistryPromotesPreparingRevisionWhileRetiringOldServing(t *testing.T) {
	registry := newTestDeploymentRegistry()
	coordinates := deploymentCoordinates{tenantID: "tenant-1", appID: "app-1", environmentID: "environment-1"}
	require.NoError(t, applyDeployment(registry, "deployment-1", coordinates, 1, "revision-old", "revision-new"))
	require.NoError(t, registry.CommitLoaded("deployment-1", "revision-old", 1, PreparedRevision{}))
	retiring := deploymentState{
		deploymentID: "deployment-1", coordinates: coordinates, controlGeneration: 2,
		serving: revisionAssignment{revisionID: "revision-new", generation: 2},
		retirements: []retirementState{{
			retirementID: "retirement-1", revisionID: "revision-old", assignmentGeneration: 1,
		}},
	}
	changes, err := registry.ApplyAssignments([]deploymentState{retiring})
	require.NoError(t, err)
	require.Len(t, changes.Loads, 1)
	require.Equal(t, "revision-new", changes.Loads[0].revision.RevisionID)
	require.Len(t, changes.Unloads, 1)
	completeUnloads(registry, changes.Unloads)
	servingRevisionID, _, ok := deploymentActiveRevisionIDs(registry, "deployment-1")
	require.True(t, ok)
	require.Equal(t, "revision-new", servingRevisionID)
	_, ok = registry.revisionDebugState("deployment-1", "revision-new")
	require.True(t, ok)
}

func applyAssignmentSet(registry *deploymentRegistry, states ...deploymentState) ([]revisionUnload, error) {
	changes, err := registry.ApplyAssignments(states)
	return changes.Unloads, err
}

func applyDeployment(
	registry *deploymentRegistry,
	deploymentID string,
	coordinates deploymentCoordinates,
	generation int64,
	servingRevisionID, preparingRevisionID string,
) error {
	serving := revisionAssignment{}
	if servingRevisionID != "" {
		serving = revisionAssignment{revisionID: servingRevisionID, generation: generation}
	}
	preparing := revisionAssignment{}
	if preparingRevisionID != "" {
		preparing = revisionAssignment{revisionID: preparingRevisionID, generation: generation}
	}
	_, err := applyAssignmentSet(registry, deploymentState{
		deploymentID:      deploymentID,
		coordinates:       coordinates,
		controlGeneration: generation,
		serving:           serving,
		preparing:         preparing,
	})
	return err
}

func applyRunnerAssignments(runner *Runner, states ...deploymentState) error {
	changes, err := runner.registry.ApplyAssignments(states)
	if err != nil {
		return err
	}
	runner.controller.unload(context.Background(), changes.Unloads)
	return nil
}

func completeUnloads(registry *deploymentRegistry, unloads []revisionUnload) {
	for _, unload := range unloads {
		for _, cancel := range unload.cancels {
			cancel(errRevisionRetired)
		}
		registry.CompleteUnload(unload)
	}
}

func retiredDeploymentState(target WorkflowTarget, generation int64) deploymentState {
	return deploymentState{
		deploymentID: target.DeploymentID,
		coordinates: deploymentCoordinates{
			tenantID:      target.TenantID,
			appID:         target.AppID,
			environmentID: target.EnvironmentID,
		},
		controlGeneration: generation,
		retirements:       []retirementState{testRetirement(target.RevisionID, target.Generation)},
	}
}

func newTestDeploymentRegistry() *deploymentRegistry {
	return newDeploymentRegistry()
}

func revisionReady(registry *deploymentRegistry, deploymentID, revisionID string) bool {
	state, ok := registry.revisionDebugState(deploymentID, revisionID)
	return ok && state.Prepared != nil && state.State == RevisionReady
}

func revisionStateOf(registry *deploymentRegistry, deploymentID, revisionID string) RevisionState {
	state, _ := registry.revisionDebugState(deploymentID, revisionID)
	return state.State
}

func deploymentActiveRevisionIDs(registry *deploymentRegistry, deploymentID string) (servingRevisionID, preparingRevisionID string, ok bool) {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	deployment, ok := registry.deployments[deploymentID]
	if !ok {
		return "", "", false
	}
	return deployment.serving.revisionID, deployment.preparing.revisionID, true
}

func TestServingObservationsCoverOnlyTheServingRevision(t *testing.T) {
	registry := newTestDeploymentRegistry()
	coordinates := deploymentCoordinates{tenantID: "tenant-1", appID: "app-1", environmentID: "environment-1"}
	_, err := applyAssignmentSet(registry,
		deploymentState{
			deploymentID:      "deployment-a",
			coordinates:       coordinates,
			controlGeneration: 2,
			serving:           revisionAssignment{revisionID: "revision-a", generation: 2},
			preparing:         revisionAssignment{revisionID: "revision-b", generation: 2},
		},
		deploymentState{
			deploymentID:      "deployment-b",
			coordinates:       coordinates,
			controlGeneration: 3,
			serving:           revisionAssignment{revisionID: "revision-c", generation: 3},
		},
		deploymentState{
			deploymentID:      "deployment-c",
			coordinates:       coordinates,
			controlGeneration: 1,
			preparing:         revisionAssignment{revisionID: "revision-d", generation: 1},
		},
	)
	require.NoError(t, err)
	shouldLoad, err := registry.BeginLoad("deployment-a", "revision-a", 2)
	require.NoError(t, err)
	require.True(t, shouldLoad)
	require.NoError(t, registry.CommitLoaded("deployment-a", "revision-a", 2, PreparedRevision{}))
	require.True(t, registry.MarkLoadFailedIfCurrent(
		"deployment-b",
		"revision-c",
		3,
		FailureStageGraphonLoad,
		errors.New("graphon refused the dsl"),
	))

	require.Equal(t, []enterpriseclient.ServingObservation{
		{
			DeploymentID: "deployment-a",
			RevisionID:   "revision-a",
			Residency:    enterpriseclient.AssignmentResidencyResident,
		},
		{
			DeploymentID: "deployment-b",
			RevisionID:   "revision-c",
			Residency:    enterpriseclient.AssignmentResidencyFailed,
			FailureStage: string(FailureStageGraphonLoad),
			Message:      "graphon refused the dsl",
		},
	}, registry.ServingObservations())
}
