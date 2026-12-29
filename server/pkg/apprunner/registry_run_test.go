package apprunner

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/stretchr/testify/require"
)

func TestDeploymentRegistryOpenRunCloseIsIdempotent(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	runCtx, cancel := context.WithCancel(context.Background())

	run, err := registry.OpenRun(target, "run-1", func(error) { cancel() })
	require.NoError(t, err)
	require.Equal(t, 1, registry.TotalInflight())

	run.Close()
	run.Close()

	require.ErrorIs(t, runCtx.Err(), context.Canceled)
	require.Zero(t, registry.TotalInflight())
}

func TestDeploymentRegistryUsesLocalTimeForAdmissionDeadline(t *testing.T) {
	registry := newTestDeploymentRegistry()
	now := time.Date(2026, time.August, 2, 9, 0, 0, 0, time.UTC)
	registry.now = func() time.Time { return now }
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	target.Generation = 1
	target.RequestExpiresAt = now.Add(time.Minute)
	_, cancel := context.WithCancel(context.Background())

	run, err := registry.OpenRun(target, "run-before-deadline", func(error) { cancel() })
	require.NoError(t, err)
	run.Close()

	now = now.Add(2 * time.Minute)
	run, err = registry.OpenRun(target, "run-after-deadline", func(error) { cancel() })
	require.ErrorIs(t, err, ErrRequestIdentityExpired)
	require.Nil(t, run)
}

func TestDeploymentRegistryEarlyCancelStopsTheRunItBeat(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)

	require.NoError(t, registry.CancelRun(target, "task-1"))

	_, err := registry.OpenRun(target, "task-1", func(error) {})
	require.ErrorIs(t, err, errRunCanceled)
	require.Zero(t, registry.TotalInflight())

	run, err := registry.OpenRun(target, "task-1", func(error) {})
	require.NoError(t, err, "the tombstone is consumed once, not standing")
	run.Close()
}

func TestDeploymentRegistryEarlyCancelTombstoneExpires(t *testing.T) {
	registry := newTestDeploymentRegistry()
	now := time.Date(2026, time.August, 2, 9, 0, 0, 0, time.UTC)
	registry.now = func() time.Time { return now }
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	target.RequestExpiresAt = now.Add(time.Hour)
	require.NoError(t, registry.CancelRun(target, "task-1"))

	now = now.Add(cancelTombstoneTTL + time.Second)

	run, err := registry.OpenRun(target, "task-1", func(error) {})
	require.NoError(t, err)
	require.Empty(t, registry.pendingCancels)
	run.Close()
}

func TestDeploymentRegistryEarlyCancelRejectsUnknownTarget(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	unknown := target
	unknown.RevisionID = "revision-2"

	require.ErrorIs(t, registry.CancelRun(unknown, "task-1"), errRevisionNotAssigned)
	require.Empty(t, registry.pendingCancels)
}

func TestDeploymentRegistryKeepsServingAssignmentGenerationDuringPreparation(t *testing.T) {
	registry := newTestDeploymentRegistry()
	now := time.Date(2026, 7, 31, 10, 0, 0, 0, time.UTC)
	registry.now = func() time.Time { return now }
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	target.Generation = 1
	target.RequestExpiresAt = now.Add(runtimeidentity.RequestIdentityLifetime)
	coordinates := deploymentCoordinates{tenantID: target.TenantID, appID: target.AppID, environmentID: target.EnvironmentID}
	_, err := applyAssignmentSet(registry, deploymentState{
		deploymentID:      target.DeploymentID,
		coordinates:       coordinates,
		controlGeneration: 2,
		serving:           revisionAssignment{revisionID: target.RevisionID, generation: target.Generation},
		preparing:         revisionAssignment{revisionID: "revision-2", generation: 2},
	})
	require.NoError(t, err)
	_, cancel := context.WithCancel(context.Background())
	run, err := registry.OpenRun(target, "task-1", func(error) { cancel() })
	require.NoError(t, err)
	run.Close()
}

func TestDeploymentRegistryUnloadInProgressRejectsRun(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	unloads, err := applyAssignmentSet(registry)
	require.NoError(t, err)
	require.Len(t, unloads, 1)

	run, err := registry.OpenRun(target, "run-1", func(error) {})

	require.ErrorIs(t, err, errRevisionNotServing)
	require.Nil(t, run)
	require.Zero(t, registry.TotalInflight())
	registry.CompleteUnload(unloads[0])
	_, err = registry.OpenRun(target, "run-2", func(error) {})
	require.ErrorIs(t, err, errRevisionNotAssigned)
}

func TestDeploymentRegistryUnloadIssuesSingleToken(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)

	first, err := applyAssignmentSet(registry)
	require.NoError(t, err)
	second, err := applyAssignmentSet(registry)
	require.NoError(t, err)

	require.Len(t, first, 1)
	require.Empty(t, second)
	require.Equal(t, target.DeploymentID, first[0].deploymentID)
	require.Equal(t, target.RevisionID, first[0].revisionID)
}

func TestDeploymentRegistryRejectsReAdoptionWhileUnloadInProgress(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	coordinates := deploymentCoordinates{tenantID: target.TenantID, appID: target.AppID, environmentID: target.EnvironmentID}
	unloads, err := applyAssignmentSet(registry)
	require.NoError(t, err)
	require.Len(t, unloads, 1)

	err = applyDeployment(registry, target.DeploymentID, coordinates, 2, target.RevisionID, "")

	require.ErrorIs(t, err, errRevisionUnloadInProgress)
	registry.CompleteUnload(unloads[0])
	require.NoError(t, applyDeployment(registry, target.DeploymentID, coordinates, 2, target.RevisionID, ""))
}

func TestDeploymentRegistryRejectsRetirementReplacementWhileUnloadInProgress(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	coordinates := deploymentCoordinates{tenantID: target.TenantID, appID: target.AppID, environmentID: target.EnvironmentID}
	first := testRetirement(target.RevisionID, 1)
	retiring := deploymentState{
		deploymentID:      target.DeploymentID,
		coordinates:       coordinates,
		controlGeneration: 2,
		retirements:       []retirementState{first},
	}
	unloads, err := applyAssignmentSet(registry, retiring)
	require.NoError(t, err)
	require.Len(t, unloads, 1)

	second := testRetirement(target.RevisionID, 2)
	second.retirementID = "retirement-2"
	_, err = applyAssignmentSet(registry, deploymentState{
		deploymentID:      target.DeploymentID,
		coordinates:       coordinates,
		controlGeneration: 3,
		retirements:       []retirementState{second},
	})

	require.ErrorIs(t, err, errRevisionUnloadInProgress)
	registry.CompleteUnload(unloads[0])
	_, present := registry.revisionDebugState(target.DeploymentID, target.RevisionID)
	require.False(t, present)
	require.NotContains(t, registry.revisionOwners, target.RevisionID)
	registry.CompleteUnload(unloads[0])
}

func TestDeploymentRegistryRejectedSetLeavesNoNewDeployment(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	coordinates := deploymentCoordinates{tenantID: target.TenantID, appID: target.AppID, environmentID: target.EnvironmentID}

	_, err := applyAssignmentSet(registry,
		deploymentState{
			deploymentID:      target.DeploymentID,
			coordinates:       coordinates,
			controlGeneration: 1,
			serving:           revisionAssignment{revisionID: target.RevisionID, generation: 1},
		},
		deploymentState{
			deploymentID:      "deployment-2",
			coordinates:       deploymentCoordinates{tenantID: "tenant-2"},
			controlGeneration: 1,
			retirements:       []retirementState{testRetirement(target.RevisionID, 1)},
		},
	)

	require.ErrorIs(t, err, errRevisionOwnedByAnotherDeployment)
	_, _, exists := deploymentActiveRevisionIDs(registry, "deployment-2")
	require.False(t, exists)
	require.Len(t, registry.revisionOwners, 1)
}

func TestDeploymentRegistryOpenRunRejectsPreparingRevision(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := WorkflowTarget{
		TenantID:      "tenant-1",
		AppID:         "app-1",
		EnvironmentID: "environment-1",
		DeploymentID:  "deployment-1",
		RevisionID:    "revision-1",
	}
	coordinates := deploymentCoordinates{tenantID: target.TenantID, appID: target.AppID, environmentID: target.EnvironmentID}
	require.NoError(t, applyDeployment(registry, target.DeploymentID, coordinates, 1, "", target.RevisionID))
	require.NoError(t, registry.CommitLoaded(target.DeploymentID, target.RevisionID, 1, PreparedRevision{}))

	run, err := registry.OpenRun(target, "run-1", func(error) {})

	require.ErrorIs(t, err, errRevisionNotServing)
	require.Nil(t, run)
	require.Zero(t, registry.TotalInflight())
}

func TestDeploymentRegistryOpenRunAdmitsReadyRevisionAcrossCutoverResponseGap(t *testing.T) {
	registry := newTestDeploymentRegistry()
	now := time.Date(2026, time.August, 26, 10, 0, 0, 0, time.UTC)
	registry.now = func() time.Time { return now }
	target := WorkflowTarget{
		TenantID:         "tenant-1",
		AppID:            "app-1",
		EnvironmentID:    "environment-1",
		DeploymentID:     "deployment-1",
		RevisionID:       "revision-new",
		Generation:       14,
		RequestExpiresAt: now.Add(time.Minute),
	}
	coordinates := deploymentCoordinates{tenantID: target.TenantID, appID: target.AppID, environmentID: target.EnvironmentID}
	require.NoError(t, applyDeployment(registry, target.DeploymentID, coordinates, 13, "revision-old", target.RevisionID))
	require.NoError(t, registry.CommitLoaded(target.DeploymentID, target.RevisionID, 13, PreparedRevision{}))

	run, err := registry.OpenRun(target, "run-1", func(error) {})

	require.NoError(t, err)
	require.NotNil(t, run)
	run.Close()
}

func TestDeploymentRegistryUnloadAfterOpenRunReturnsCancelableRuns(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	runCtx, cancel := context.WithCancel(context.Background())
	run, err := registry.OpenRun(target, "run-1", func(error) { cancel() })
	require.NoError(t, err)

	unloads, err := applyAssignmentSet(registry)
	require.NoError(t, err)
	require.Len(t, unloads, 1)
	require.NoError(t, runCtx.Err())
	require.Equal(t, 1, registry.TotalInflight())

	unloads[0].cancels[0](errRevisionRetired)
	require.ErrorIs(t, runCtx.Err(), context.Canceled)
	run.Close()
	require.Zero(t, registry.TotalInflight())
	registry.CompleteUnload(unloads[0])
}

func TestDeploymentRegistryUnloadedCancelCanReenterRegistry(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	canceled := make(chan struct{})
	cancel := func() {
		registry.revisionDebugState(target.DeploymentID, target.RevisionID)
		close(canceled)
	}
	_, err := registry.OpenRun(target, "run-1", func(error) { cancel() })
	require.NoError(t, err)

	unloads, err := applyAssignmentSet(registry)
	require.NoError(t, err)
	completeUnloads(registry, unloads)

	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("run cancellation held a registry lock")
	}
}

func TestDeploymentRegistryCancelRunCallbackCanReenterRegistry(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	canceled := make(chan struct{})
	cancel := func() {
		registry.revisionDebugState(target.DeploymentID, target.RevisionID)
		close(canceled)
	}
	_, err := registry.OpenRun(target, "run-1", func(error) { cancel() })
	require.NoError(t, err)
	finished := make(chan error, 1)
	go func() {
		finished <- registry.CancelRun(target, "run-1")
	}()

	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("cancel callback held a registry lock")
	}
	require.NoError(t, <-finished)
}

func TestDeploymentRegistryOldLeaseDoesNotReleaseNewRun(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	oldCtx, oldCancel := context.WithCancel(context.Background())
	oldRun, err := registry.OpenRun(target, "task-1", func(error) { oldCancel() })
	require.NoError(t, err)

	unloads, err := applyAssignmentSet(registry)
	require.NoError(t, err)
	registry.CompleteUnload(unloads[0])
	target = loadServingRevision(t, registry, target.DeploymentID, target.RevisionID, 2)
	newCtx, newCancel := context.WithCancel(context.Background())
	newRun, err := registry.OpenRun(target, "task-1", func(error) { newCancel() })
	require.NoError(t, err)

	oldRun.Close()

	require.ErrorIs(t, oldCtx.Err(), context.Canceled)
	require.NoError(t, newCtx.Err())
	require.Equal(t, 1, registry.TotalInflight())
	newRun.Close()
}

func TestDeploymentRegistryRejectsRevisionOwnedByAnotherDeployment(t *testing.T) {
	registry := newTestDeploymentRegistry()
	first := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	coordinates := deploymentCoordinates{tenantID: "tenant-2", appID: "app-2", environmentID: "environment-2"}
	claim := deploymentState{
		deploymentID:      "deployment-2",
		coordinates:       coordinates,
		controlGeneration: 1,
		serving:           revisionAssignment{revisionID: first.RevisionID, generation: 1},
	}

	_, err := applyAssignmentSet(registry, claim)

	require.ErrorIs(t, err, errRevisionOwnedByAnotherDeployment)
	_, _, exists := deploymentActiveRevisionIDs(registry, "deployment-2")
	require.False(t, exists)
	unloads, err := applyAssignmentSet(registry)
	require.NoError(t, err)
	_, err = applyAssignmentSet(registry, claim)
	require.ErrorIs(t, err, errRevisionOwnedByAnotherDeployment,
		"the revision stays owned until its unload is accepted back")
	registry.CompleteUnload(unloads[0])
	_, err = applyAssignmentSet(registry, claim)
	require.NoError(t, err)
}

func TestDeploymentRegistryReportsInflightRunsForDebugUnload(t *testing.T) {
	registry := newTestDeploymentRegistry()
	target := loadServingRevision(t, registry, "deployment-1", "revision-1", 1)
	runCtx, cancel := context.WithCancel(context.Background())
	run, err := registry.OpenRun(target, "run-1", func(error) { cancel() })
	require.NoError(t, err)

	require.True(t, registry.hasInflightRuns(target.DeploymentID))
	require.False(t, registry.hasInflightRuns("deployment-2"))

	run.Close()
	require.ErrorIs(t, runCtx.Err(), context.Canceled)
	require.False(t, registry.hasInflightRuns(target.DeploymentID))
}

func TestDeploymentRegistryCloseRacesWithUnload(t *testing.T) {
	for i := range 100 {
		registry := newTestDeploymentRegistry()
		deploymentID := fmt.Sprintf("deployment-%d", i)
		target := loadServingRevision(t, registry, deploymentID, "revision-1", 1)
		runCtx, cancel := context.WithCancel(context.Background())
		run, err := registry.OpenRun(target, "run-1", func(error) { cancel() })
		require.NoError(t, err)
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			run.Close()
		}()
		go func() {
			defer wg.Done()
			<-start
			unloads, applyErr := applyAssignmentSet(registry)
			require.NoError(t, applyErr)
			completeUnloads(registry, unloads)
		}()

		close(start)
		wg.Wait()

		require.ErrorIs(t, runCtx.Err(), context.Canceled)
		require.Zero(t, registry.TotalInflight())
	}
}

func loadServingRevision(
	t *testing.T,
	registry *deploymentRegistry,
	deploymentID string,
	revisionID string,
	generation int64,
) WorkflowTarget {
	t.Helper()
	target := WorkflowTarget{
		TenantID:         "tenant-" + deploymentID,
		AppID:            "app-" + deploymentID,
		EnvironmentID:    "environment-" + deploymentID,
		DeploymentID:     deploymentID,
		RevisionID:       revisionID,
		Generation:       generation,
		RequestExpiresAt: time.Date(2100, time.January, 1, 0, 0, 0, 0, time.UTC),
	}
	coordinates := deploymentCoordinates{tenantID: target.TenantID, appID: target.AppID, environmentID: target.EnvironmentID}
	require.NoError(t, applyDeployment(registry, deploymentID, coordinates, generation, revisionID, ""))
	require.NoError(t, registry.CommitLoaded(deploymentID, revisionID, generation, PreparedRevision{}))
	return target
}

func testRetirement(revisionID string, generation int64) retirementState {
	return retirementState{
		retirementID:         "retirement-" + revisionID,
		revisionID:           revisionID,
		assignmentGeneration: generation,
	}
}

func TestRequestIdentityExpiredBoundary(t *testing.T) {
	expiresAt := time.Date(2026, 7, 31, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		now       time.Time
		expiresAt time.Time
		expired   bool
	}{
		{name: "before expiry", now: expiresAt.Add(-time.Nanosecond), expiresAt: expiresAt, expired: false},
		{name: "at expiry instant", now: expiresAt, expiresAt: expiresAt, expired: true},
		{name: "after expiry", now: expiresAt.Add(time.Nanosecond), expiresAt: expiresAt, expired: true},
		{name: "zero expiry", now: expiresAt, expiresAt: time.Time{}, expired: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.expired, requestIdentityExpired(tt.now, tt.expiresAt))
		})
	}
}
