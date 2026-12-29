package apprunner

import (
	"errors"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
	"github.com/stretchr/testify/require"
)

func TestApplyAssignmentsKeepsEveryAuthorizedDeployment(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	first := testDeployment(1, "revision-1", "")
	second := first
	second.DeploymentID = "55555555-5555-4555-8555-555555555555"
	second.EnvironmentID = "66666666-6666-4666-8666-666666666666"
	second.Serving = &enterpriseclient.RevisionAssignment{RevisionID: "revision-2", Generation: 1}

	err := applyAssignments(t, runner, first, second)

	require.NoError(t, err)
	require.ElementsMatch(t, []string{first.DeploymentID, second.DeploymentID}, runner.registry.deploymentIDs())
}

func TestApplyAssignmentsHardCutsOverMissingDeployment(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))

	require.NoError(t, applyAssignments(t, runner))

	require.Empty(t, runner.registry.deploymentIDs())
}

func TestReconcileAppliesAssignmentRevisionWhenRevisionLoadFails(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	client := runner.controlPlane.(*fakeControlPlane)
	client.assignments = []enterpriseclient.DeploymentAssignment{deployment}
	client.fetchErrs[deployment.Serving.RevisionID] = errors.New("fetch failed")

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	require.Equal(t, int64(1), runner.controller.appliedAssignmentRevision)
	require.Equal(t,
		RevisionFailed,
		revisionStateOf(runner.registry, deployment.DeploymentID, deployment.Serving.RevisionID))
	require.True(t, runner.Ready().InitialReconcileDone)
}

func TestApplyAssignmentsRejectsWholeSetWhenOneDeploymentConflicts(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	current := testDeployment(2, "revision-current", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(current))
	stale := testDeployment(1, "revision-stale", "")
	healthy := testDeployment(1, "revision-healthy", "")
	healthy.DeploymentID = "55555555-5555-4555-8555-555555555555"
	healthy.EnvironmentID = "66666666-6666-4666-8666-666666666666"

	err := applyAssignments(t, runner, stale, healthy)

	require.Error(t, err)
	require.True(t, isRuntimeReconcileError(err))
	requireRunError(t, err, RunFailureServiceNotReady)
	require.False(t, revisionReady(runner.registry, healthy.DeploymentID, healthy.Serving.RevisionID))
	require.Equal(t, []string{current.DeploymentID}, runner.registry.deploymentIDs())
	require.Zero(t, runner.controller.appliedAssignmentRevision)
}

func applyAssignments(
	t *testing.T,
	runner *Runner,
	assignments ...enterpriseclient.DeploymentAssignment,
) error {
	t.Helper()
	_, err := runner.controller.applyAssignments(
		t.Context(),
		assignments,
		runner.controller.appliedAssignmentRevision+1,
	)
	return err
}

func seedDeploymentState(t *testing.T, runner *Runner, states ...deploymentState) {
	t.Helper()
	require.NoError(t, applyRunnerAssignments(runner, states...))
}
