package data

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entenvironment "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environment"
)

var _ basedata.AttachableTransactionalRepository[biz.DeploymentTxRepo] = (*deploymentRepo)(nil)

func TestDeploymentRepoRejectsInvalidTransitionsBeforeAccessingDatabase(t *testing.T) {
	repo := &deploymentRepo{}
	deploymentID := uuid.New()

	applied, err := repo.ApplyTransition(t.Context(), deploymentID, biz.DeploymentTransition{}, biz.SubTransitions{})

	require.ErrorIs(t, err, biz.ErrInvalidArgument)
	require.False(t, applied)

	err = repo.AdmitCandidate(t.Context(), biz.AdmitCandidateCmd{
		DeploymentID:               deploymentID,
		ExpectedEnvironmentVersion: 1,
	}, seedCPUQuota)

	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

func TestDeploymentRepoCandidateCutover(t *testing.T) {
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	revisions := NewDeploymentRevisionRepo(data.EnterpriseClient())
	artifacts := NewArtifactRepo(data.EnterpriseClient())
	deployment := createDeployment(t, deployments)
	revision := newPromoteRevision(t, artifacts, deployment, time.Now().UTC())
	require.NoError(t, createRevisionInTx(t.Context(), revisions, revision, nil, nil))

	require.NoError(t, admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: 1,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota))
	candidate := getDeployment(t, deployments, deployment.ID)
	closeTransition, err := candidate.ControlState().CloseAdmission()
	require.NoError(t, err)
	closed, err := applyTransitionInTx(t.Context(), deployments, deployment.ID, closeTransition, biz.SubTransitions{})
	require.NoError(t, err)
	require.True(t, closed)

	closedDeployment := getDeployment(t, deployments, deployment.ID)
	commitTransition, err := closedDeployment.ControlState().CommitCandidate()
	require.NoError(t, err)
	applied, err := commitCandidateInTx(t.Context(), deployments, deployment.ID, commitTransition)
	require.NoError(t, err)
	require.True(t, applied)
	serving := getDeployment(t, deployments, deployment.ID)
	require.Equal(t, revision.ID, *serving.ServingRevisionID)
	require.Nil(t, serving.CandidateRevisionID)
	require.Equal(t, biz.AdmissionStateOpen, serving.Admission)
	require.Equal(t, candidate.Generation+1, serving.Generation)
}

func TestDeploymentRepoPurgeInactiveRemovesRuntimeStateAndKeepsOperationHistory(t *testing.T) {
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	operations := NewDeploymentOperationRepo(data.EnterpriseClient())
	retirements := NewRevisionRetirementRepo(data.EnterpriseClient())
	fixture := newRetirementFixture(t, data)
	now := time.Now().UTC()
	retirement := fixture.retirement(now, 1)
	require.NoError(t, createRevisionRetirementInTx(t.Context(), retirements, retirement))
	pruned, err := pruneDueRevisionRetirementsInTx(t.Context(), retirements, retirement.ForcePruneAt, 100)
	require.NoError(t, err)
	require.Equal(t, 1, pruned.Count)

	operation := newProcessingDeploymentOperation(now)
	operation.TenantID = fixture.deployment.TenantID
	operation.AppID = fixture.deployment.AppID
	operation.EnvironmentID = fixture.deployment.EnvironmentID
	require.NoError(t, operations.CreateProcessing(t.Context(), operation))
	require.NoError(t, operations.FailProcessing(t.Context(), biz.FinalizeDeploymentOperationCmd{
		ID: operation.ID,
		Failure: &biz.DeploymentOperationFailure{
			Code: biz.DeploymentOperationFailureCodeInternalError,
		},
		FinalizedAt: now.Add(time.Second),
	}))

	var purged int
	require.NoError(t, basedata.WithTx(t.Context(), deployments, func(ctx context.Context, tx biz.DeploymentTxRepo) error {
		var err error
		purged, err = tx.PurgeInactive(ctx, 100)
		return err
	}))

	require.Equal(t, 1, purged)
	_, err = deployments.Get(t.Context(), fixture.deployment.ID)
	require.ErrorIs(t, err, biz.ErrDeploymentNotFound)
	_, err = NewDeploymentRevisionRepo(data.EnterpriseClient()).Get(t.Context(), fixture.revision.ID)
	require.ErrorIs(t, err, biz.ErrRevisionNotFound)
	_, err = NewRunnerRepo(data.EnterpriseClient()).Get(t.Context(), fixture.runner.ID)
	require.ErrorIs(t, err, biz.ErrRunnerNotFound)
	storedOperation, err := operations.Get(t.Context(), operation.ID)
	require.NoError(t, err)
	require.Equal(t, biz.DeploymentOperationStatusFailed, storedOperation.Status)
}

func TestDeploymentRepoPurgeInactiveKeepsActiveRetirement(t *testing.T) {
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	retirements := NewRevisionRetirementRepo(data.EnterpriseClient())
	fixture := newRetirementFixture(t, data)
	require.NoError(t, createRevisionRetirementInTx(
		t.Context(), retirements, fixture.retirement(time.Now().UTC(), 1),
	))

	var purged int
	require.NoError(t, basedata.WithTx(t.Context(), deployments, func(ctx context.Context, tx biz.DeploymentTxRepo) error {
		var err error
		purged, err = tx.PurgeInactive(ctx, 100)
		return err
	}))

	require.Zero(t, purged)
	_, err := deployments.Get(t.Context(), fixture.deployment.ID)
	require.NoError(t, err)
}

func TestDeploymentRepoPurgeInactiveKeepsDeploymentWithActiveOperation(t *testing.T) {
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	operations := NewDeploymentOperationRepo(data.EnterpriseClient())
	deployment := createDeployment(t, deployments)
	operation := newProcessingDeploymentOperation(time.Now().UTC())
	operation.TenantID = deployment.TenantID
	operation.AppID = deployment.AppID
	operation.EnvironmentID = deployment.EnvironmentID
	require.NoError(t, operations.CreateProcessing(t.Context(), operation))

	var purged int
	require.NoError(t, basedata.WithTx(t.Context(), deployments, func(ctx context.Context, tx biz.DeploymentTxRepo) error {
		var err error
		purged, err = tx.PurgeInactive(ctx, 100)
		return err
	}))

	require.Zero(t, purged)
	_, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
}

func TestDeploymentRepoDesiredStateBumpsAssignmentRevision(t *testing.T) {
	data, _ := newTestData(t)
	environments := NewEnvironmentRepo(data.EnterpriseClient())
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	revisions := NewDeploymentRevisionRepo(data.EnterpriseClient())
	artifacts := NewArtifactRepo(data.EnterpriseClient())
	deployment := createDeployment(t, deployments)
	revision := newPromoteRevision(t, artifacts, deployment, time.Now().UTC())
	require.NoError(t, createRevisionInTx(t.Context(), revisions, revision, nil, nil))

	environment, err := environments.Get(t.Context(), deployment.EnvironmentID)
	require.NoError(t, err)
	require.EqualValues(t, 1, environment.AssignmentRevision)

	require.NoError(t, admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota))
	environment, err = environments.Get(t.Context(), deployment.EnvironmentID)
	require.NoError(t, err)
	require.EqualValues(t, 2, environment.AssignmentRevision)

	conflicting := newPromoteRevision(t, artifacts, deployment, time.Now().UTC().Add(time.Second))
	require.NoError(t, createRevisionInTx(t.Context(), revisions, conflicting, nil, nil))
	current := getDeployment(t, deployments, deployment.ID)
	err = admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, conflicting.ID),
	}, seedCPUQuota)
	require.ErrorIs(t, err, biz.ErrDeploymentConflict)
	environment, err = environments.Get(t.Context(), deployment.EnvironmentID)
	require.NoError(t, err)
	require.EqualValues(t, 2, environment.AssignmentRevision)

	clearTransition, err := current.ControlState().ClearCandidate()
	require.NoError(t, err)
	cleared, err := clearCandidateInTx(t.Context(), deployments, deployment.ID, clearTransition)
	require.NoError(t, err)
	require.True(t, cleared)
	environment, err = environments.Get(t.Context(), deployment.EnvironmentID)
	require.NoError(t, err)
	require.EqualValues(t, 3, environment.AssignmentRevision)

	cleared, err = clearCandidateInTx(t.Context(), deployments, deployment.ID, clearTransition)
	require.NoError(t, err)
	require.False(t, cleared)
	environment, err = environments.Get(t.Context(), deployment.EnvironmentID)
	require.NoError(t, err)
	require.EqualValues(t, 3, environment.AssignmentRevision)
}

func TestDeploymentRepoGetInEnvironmentRejectsWrongEnvironment(t *testing.T) {
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	deployment := createDeployment(t, deployments)

	got, err := deployments.GetInEnvironment(t.Context(), deployment.EnvironmentID, deployment.ID)
	require.NoError(t, err)
	require.Equal(t, deployment.ID, got.ID)

	_, err = deployments.GetInEnvironment(t.Context(), uuid.New(), deployment.ID)
	require.ErrorIs(t, err, biz.ErrDeploymentNotFound)
}

func TestDeploymentRepoAdmitCandidateUsesCandidateRoleAsOwner(t *testing.T) {
	for _, status := range []appdeploy.RevisionStatus{
		appdeploy.RevisionStatusPreparing,
		appdeploy.RevisionStatusReady,
	} {
		t.Run(string(status), func(t *testing.T) {
			data, _ := newTestData(t)
			deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
			revisions := NewDeploymentRevisionRepo(data.EnterpriseClient())
			artifacts := NewArtifactRepo(data.EnterpriseClient())
			deployment := createDeployment(t, deployments)

			historical := newPromoteRevision(t, artifacts, deployment, time.Now().UTC())
			require.NoError(t, createRevisionInTx(t.Context(), revisions, historical, nil, nil))
			if status == appdeploy.RevisionStatusReady {
				forceRevisionReady(t, data.EnterpriseClient(), historical.ID)
			}

			candidate := newPromoteRevision(t, artifacts, deployment, time.Now().UTC().Add(time.Second))
			require.NoError(t, createRevisionInTx(t.Context(), revisions, candidate, nil, nil))
			require.NoError(t, admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
				DeploymentID:               deployment.ID,
				ExpectedEnvironmentVersion: 1,
				Transition:                 admitCandidateTransition(t, deployment, candidate.ID),
			}, seedCPUQuota))
			current := getDeployment(t, deployments, deployment.ID)
			require.Equal(t, candidate.ID, *current.CandidateRevisionID)

			competitor := newPromoteRevision(t, artifacts, deployment, time.Now().UTC().Add(2*time.Second))
			require.NoError(t, createRevisionInTx(t.Context(), revisions, competitor, nil, nil))
			err := admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
				DeploymentID:               deployment.ID,
				ExpectedEnvironmentVersion: 1,
				Transition:                 admitCandidateTransition(t, deployment, competitor.ID),
			}, seedCPUQuota)
			require.ErrorIs(t, err, biz.ErrDeploymentConflict)
			after := getDeployment(t, deployments, deployment.ID)
			require.Equal(t, candidate.ID, *after.CandidateRevisionID)
		})
	}
}

func TestDeploymentRepoAdmitCandidateValidatesTargetAndEnvironmentVersion(t *testing.T) {
	tests := []struct {
		name      string
		target    bool
		markReady bool
		version   int
		envReady  bool
		wantErr   error
	}{
		{name: "targetless ready requires matching ready environment", version: 1, envReady: true},
		{name: "targetless ready rejects candidate environment", version: 1, wantErr: biz.ErrEnvironmentNotReady},
		{name: "targetless ready requires environment version", envReady: true, wantErr: biz.ErrInvalidArgument},
		{name: "target bearing preparing accepts matching ready environment", target: true, version: 1, envReady: true},
		{name: "target bearing ready is rejected", target: true, markReady: true, version: 1, envReady: true, wantErr: biz.ErrRevisionNotFound},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data, _ := newTestData(t)
			deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
			revisions := NewDeploymentRevisionRepo(data.EnterpriseClient())
			artifacts := NewArtifactRepo(data.EnterpriseClient())
			deployment := createDeployment(t, deployments)
			if !test.envReady {
				require.NoError(t, (*enterprise_ent.Client)(data.EnterpriseClient()).Environment.UpdateOneID(deployment.EnvironmentID).SetStatus(appdeploy.EnvironmentStatusPending).Exec(t.Context()))
			}
			revision := newRevision(deployment.ID, time.Now().UTC())
			if test.target {
				revision = newPromoteRevision(t, artifacts, deployment, revision.CreatedAt)
			}
			require.NoError(t, createRevisionInTx(t.Context(), revisions, revision, nil, nil))
			if test.markReady {
				forceRevisionReady(t, data.EnterpriseClient(), revision.ID)
			}
			err := admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
				DeploymentID:               deployment.ID,
				ExpectedEnvironmentVersion: test.version,
				Transition:                 admitCandidateTransition(t, deployment, revision.ID),
			}, seedCPUQuota)
			if test.wantErr == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, test.wantErr)
		})
	}
}

func TestDeploymentRepoCommitUndeployRequiresCandidateRevision(t *testing.T) {
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	revisions := NewDeploymentRevisionRepo(data.EnterpriseClient())
	artifacts := NewArtifactRepo(data.EnterpriseClient())
	deployment := createDeployment(t, deployments)
	serving := newPromoteRevision(t, artifacts, deployment, time.Now().UTC())
	require.NoError(t, createRevisionInTx(t.Context(), revisions, serving, nil, nil))
	require.NoError(t, admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: 1,
		Transition:                 admitCandidateTransition(t, deployment, serving.ID),
	}, seedCPUQuota))
	markCandidateReady(t, deployments, revisions, serving)
	current := getDeployment(t, deployments, deployment.ID)
	closeTransition, err := current.ControlState().CloseAdmission()
	require.NoError(t, err)
	closed, err := applyTransitionInTx(t.Context(), deployments, deployment.ID, closeTransition, biz.SubTransitions{})
	require.NoError(t, err)
	require.True(t, closed)
	current = getDeployment(t, deployments, deployment.ID)
	commitTransition, err := current.ControlState().CommitCandidate()
	require.NoError(t, err)
	committed, err := commitCandidateInTx(t.Context(), deployments, deployment.ID, commitTransition)
	require.NoError(t, err)
	require.True(t, committed)
	require.NoError(t, succeedRevisionInTx(t.Context(), revisions, biz.SucceedRevisionCmd{
		RevisionID: serving.ID, ServingAssignmentGeneration: current.Generation + 1, FinalizedAt: time.Now().UTC(),
	}))
	current = getDeployment(t, deployments, deployment.ID)
	undeploy := newRevision(deployment.ID, time.Now().UTC())
	require.NoError(t, createRevisionInTx(t.Context(), revisions, undeploy, nil, nil))
	require.NoError(t, admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: 1,
		Transition:                 admitCandidateTransition(t, current, undeploy.ID),
	}, seedCPUQuota))
	current = getDeployment(t, deployments, deployment.ID)
	closeTransition, err = current.ControlState().CloseAdmission()
	require.NoError(t, err)
	closed, err = applyTransitionInTx(t.Context(), deployments, deployment.ID, closeTransition, biz.SubTransitions{})
	require.NoError(t, err)
	require.True(t, closed)
	current = getDeployment(t, deployments, deployment.ID)
	staleState := current.ControlState()
	wrongCandidateID := uuid.New()
	staleState.CandidateRevisionID = &wrongCandidateID
	undeployTransition, err := staleState.CommitUndeploy()
	require.NoError(t, err)
	committed, err = commitUndeployInTx(t.Context(), deployments, deployment.ID, undeployTransition)
	require.NoError(t, err)
	require.False(t, committed, "a stale candidate matches no row, so the swap writes nothing")
	after := getDeployment(t, deployments, deployment.ID)
	require.Equal(t, current.ServingRevisionID, after.ServingRevisionID)
	require.Equal(t, current.CandidateRevisionID, after.CandidateRevisionID)
}

func createDeployment(t *testing.T, repo biz.DeploymentRepo) *biz.Deployment {
	t.Helper()
	concrete, ok := repo.(*deploymentRepo)
	require.True(t, ok)
	environment := newEnvironment()
	environment.Mode = appdeploy.EnvironmentModeIsolated
	environment.Status = appdeploy.EnvironmentStatusReady
	require.NoError(t, createEnvironmentInTx(t.Context(), NewEnvironmentRepo(concrete.client), environment, seedCPUQuota))
	return createDeploymentForRef(t, repo, biz.DeploymentRef{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: environment.ID,
	})
}

func getDeployment(t *testing.T, repo biz.DeploymentRepo, id uuid.UUID) *biz.Deployment {
	t.Helper()
	deployment, err := repo.Get(context.Background(), id)
	require.NoError(t, err)
	return deployment
}

func newRevision(deploymentID uuid.UUID, createdAt time.Time) *biz.DeploymentRevision {
	return &biz.DeploymentRevision{
		ID:           uuid.New(),
		DeploymentID: deploymentID,
		OperationID:  uuid.New(),
		Status:       appdeploy.RevisionStatusReady,
		CreatedAt:    createdAt,
	}
}

func newPromoteRevision(t *testing.T, artifacts biz.ArtifactRepo, deployment *biz.Deployment, createdAt time.Time) *biz.DeploymentRevision {
	t.Helper()
	revision := newRevision(deployment.ID, createdAt)
	revision.Status = appdeploy.RevisionStatusPreparing
	artifactID, err := createArtifactInTx(t.Context(), artifacts, deployment.TenantID, deployment.AppID, newArtifact(t))
	require.NoError(t, err)
	sourceVersionID := uuid.New()
	revision.Target = &biz.DeploymentTarget{
		ArtifactID:      artifactID,
		SourceVersionID: sourceVersionID,
		Kind:            appdeploy.KindWorkflow,
	}
	return revision
}

func applyTransitionInTx(
	ctx context.Context,
	repo biz.DeploymentRepo,
	deploymentID uuid.UUID,
	transition biz.DeploymentTransition,
	sub biz.SubTransitions,
) (bool, error) {
	var applied bool
	err := basedata.WithTx(ctx, repo, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		var err error
		applied, err = txDeployments.ApplyTransition(ctx, deploymentID, transition, sub)
		return err
	})
	return applied, err
}

func newDeployingOperationFor(
	t *testing.T,
	operations biz.DeploymentOperationRepo,
	deployment *biz.Deployment,
	requestedAt time.Time,
) *biz.DeploymentOperation {
	t.Helper()
	operatorID := uuid.New()
	operation := &biz.DeploymentOperation{
		ID:              uuid.New(),
		TenantID:        deployment.TenantID,
		TenantName:      "Workspace",
		OperatorType:    biz.DeploymentOperatorTypeAccount,
		OperatorID:      &operatorID,
		AppID:           deployment.AppID,
		AppName:         "App",
		EnvironmentID:   deployment.EnvironmentID,
		SourceVersionID: uuid.New(),
		Type:            biz.DeploymentOperationTypeDeploy,
		Status:          biz.DeploymentOperationStatusProcessing,
		RequestedAt:     requestedAt,
	}
	require.NoError(t, operations.CreateProcessing(t.Context(), operation))
	require.NoError(t, operations.MarkDeploying(t.Context(), biz.MarkDeploymentOperationDeployingCmd{
		ID:        operation.ID,
		StartedAt: requestedAt.Add(time.Second),
	}))
	return operation
}

type lifecycleRepos struct {
	environments biz.EnvironmentRepo
	deployments  biz.DeploymentRepo
	revisions    biz.DeploymentRevisionRepo
	artifacts    biz.ArtifactRepo
	operations   biz.DeploymentOperationRepo
	retirements  biz.RevisionRetirementRepo
}

func newLifecycleRepos(t *testing.T) (lifecycleRepos, *biz.Deployment) {
	t.Helper()
	data, _ := newTestData(t)
	repos := lifecycleRepos{
		environments: NewEnvironmentRepo(data.EnterpriseClient()),
		deployments:  NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient()),
		revisions:    NewDeploymentRevisionRepo(data.EnterpriseClient()),
		artifacts:    NewArtifactRepo(data.EnterpriseClient()),
		operations:   NewDeploymentOperationRepo(data.EnterpriseClient()),
		retirements:  NewRevisionRetirementRepo(data.EnterpriseClient()),
	}
	return repos, createDeployment(t, repos.deployments)
}

func (repos lifecycleRepos) assignmentRevision(t *testing.T, environmentID uuid.UUID) int64 {
	t.Helper()
	environment, err := repos.environments.Get(t.Context(), environmentID)
	require.NoError(t, err)
	return environment.AssignmentRevision
}

func (repos lifecycleRepos) stageCandidate(
	t *testing.T,
	deployment *biz.Deployment,
	revision *biz.DeploymentRevision,
) *biz.DeploymentOperation {
	t.Helper()
	operation := newDeployingOperationFor(t, repos.operations, deployment, time.Now().UTC())
	revision.OperationID = operation.ID
	require.NoError(t, createRevisionInTx(t.Context(), repos.revisions, revision, nil, nil))
	current := getDeployment(t, repos.deployments, deployment.ID)
	require.NoError(t, admitCandidateInTx(t.Context(), repos.deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: 1,
		Transition:                 admitCandidateTransition(t, current, revision.ID),
	}, seedCPUQuota))
	return operation
}

func (repos lifecycleRepos) stageReadyCandidate(
	t *testing.T,
	deployment *biz.Deployment,
) (*biz.DeploymentRevision, *biz.DeploymentOperation) {
	t.Helper()
	revision := newPromoteRevision(t, repos.artifacts, deployment, time.Now().UTC())
	operation := repos.stageCandidate(t, deployment, revision)
	markCandidateReady(t, repos.deployments, repos.revisions, revision)
	return revision, operation
}

func (repos lifecycleRepos) closeAdmission(t *testing.T, deploymentID uuid.UUID) *biz.Deployment {
	t.Helper()
	closed := getDeployment(t, repos.deployments, deploymentID)
	transition, err := closed.ControlState().CloseAdmission()
	require.NoError(t, err)
	applied, err := applyTransitionInTx(t.Context(), repos.deployments, deploymentID, transition, biz.SubTransitions{})
	require.NoError(t, err)
	require.True(t, applied)
	return getDeployment(t, repos.deployments, deploymentID)
}

func TestDeploymentRepoApplyTransitionCASPredicateMismatch(t *testing.T) {
	repos, deployment := newLifecycleRepos(t)
	revision, _ := repos.stageReadyCandidate(t, deployment)
	current := getDeployment(t, repos.deployments, deployment.ID)
	before := repos.assignmentRevision(t, deployment.EnvironmentID)
	otherID := uuid.New()

	tests := []struct {
		name   string
		mutate func(state biz.DeploymentControlState) biz.DeploymentControlState
		build  func(state biz.DeploymentControlState) (biz.DeploymentTransition, error)
	}{
		{
			name: "generation mismatch",
			mutate: func(state biz.DeploymentControlState) biz.DeploymentControlState {
				state.Generation++
				return state
			},
			build: biz.DeploymentControlState.CloseAdmission,
		},
		{
			name: "serving revision mismatch",
			mutate: func(state biz.DeploymentControlState) biz.DeploymentControlState {
				state.ServingRevisionID = &otherID
				return state
			},
			build: biz.DeploymentControlState.CloseAdmission,
		},
		{
			name: "candidate revision mismatch",
			mutate: func(state biz.DeploymentControlState) biz.DeploymentControlState {
				state.CandidateRevisionID = &otherID
				return state
			},
			build: biz.DeploymentControlState.CloseAdmission,
		},
		{
			name: "admission mismatch",
			mutate: func(state biz.DeploymentControlState) biz.DeploymentControlState {
				state.Admission = biz.AdmissionStateClosed
				return state
			},
			build: biz.DeploymentControlState.AbortClosedCandidate,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			transition, err := test.build(test.mutate(current.ControlState()))
			require.NoError(t, err)
			applied, err := applyTransitionInTx(t.Context(), repos.deployments, deployment.ID, transition, biz.SubTransitions{})
			require.NoError(t, err)
			require.False(t, applied)
			after := getDeployment(t, repos.deployments, deployment.ID)
			require.True(t, current.ControlState().Equal(after.ControlState()))
			require.Equal(t, before, repos.assignmentRevision(t, deployment.EnvironmentID))
			stored, err := repos.revisions.Get(t.Context(), revision.ID)
			require.NoError(t, err)
			require.Equal(t, appdeploy.RevisionStatusReady, stored.Status)
		})
	}
}

func TestDeploymentRepoApplyTransitionCommitAppliesSubTransitions(t *testing.T) {
	repos, deployment := newLifecycleRepos(t)
	first, firstOperation := repos.stageReadyCandidate(t, deployment)
	closed := repos.closeAdmission(t, deployment.ID)
	finalizedAt := time.Now().UTC()

	commit, err := closed.ControlState().CommitCandidate()
	require.NoError(t, err)
	_, committed, err := commit.States()
	require.NoError(t, err)
	applied, err := applyTransitionInTx(t.Context(), repos.deployments, deployment.ID, commit, biz.SubTransitions{
		SucceedRevision: &biz.SucceedRevisionCmd{
			RevisionID:                  first.ID,
			ServingAssignmentGeneration: committed.Generation,
			FinalizedAt:                 finalizedAt,
		},
		FinalizeOperation:               &biz.OperationFinalization{OperationID: firstOperation.ID, FinalizedAt: finalizedAt},
		RecordServingAssignmentRevision: true,
	})
	require.NoError(t, err)
	require.True(t, applied)

	serving := getDeployment(t, repos.deployments, deployment.ID)
	require.Equal(t, first.ID, *serving.ServingRevisionID)
	require.Nil(t, serving.CandidateRevisionID)
	require.Equal(t, biz.AdmissionStateOpen, serving.Admission)
	require.Equal(t, repos.assignmentRevision(t, deployment.EnvironmentID), serving.ServingAssignmentRevision)
	storedFirst, err := repos.revisions.Get(t.Context(), first.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusApplied, storedFirst.Status)
	require.Equal(t, committed.Generation, storedFirst.ServingAssignmentGeneration)
	require.NotNil(t, storedFirst.FinalizedAt)
	operation, err := repos.operations.Get(t.Context(), firstOperation.ID)
	require.NoError(t, err)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, operation.Status)

	second, secondOperation := repos.stageReadyCandidate(t, serving)
	closed = repos.closeAdmission(t, deployment.ID)
	replaceCommit, err := closed.ControlState().CommitCandidate()
	require.NoError(t, err)
	_, replaced, err := replaceCommit.States()
	require.NoError(t, err)
	retirementID := uuid.New()
	applied, err = applyTransitionInTx(t.Context(), repos.deployments, deployment.ID, replaceCommit, biz.SubTransitions{
		SucceedRevision: &biz.SucceedRevisionCmd{
			RevisionID:                  second.ID,
			ServingAssignmentGeneration: replaced.Generation,
			FinalizedAt:                 finalizedAt,
		},
		FinalizeOperation: &biz.OperationFinalization{OperationID: secondOperation.ID, FinalizedAt: finalizedAt},
		CreateRetirement: &biz.RevisionRetirement{
			ID:                   retirementID,
			DeploymentID:         deployment.ID,
			RevisionID:           first.ID,
			AssignmentGeneration: storedFirst.ServingAssignmentGeneration,
			State:                appdeploy.RevisionRetirementStatePending,
			ForcePruneAt:         finalizedAt.Add(3 * time.Hour),
			CreatedAt:            finalizedAt,
			UpdatedAt:            finalizedAt,
		},
		RecordServingAssignmentRevision: true,
	})
	require.NoError(t, err)
	require.True(t, applied)

	replacedDeployment := getDeployment(t, repos.deployments, deployment.ID)
	require.Equal(t, second.ID, *replacedDeployment.ServingRevisionID)
	require.Equal(t, repos.assignmentRevision(t, deployment.EnvironmentID), replacedDeployment.ServingAssignmentRevision)
	retirements, err := repos.retirements.ListByDeploymentIDs(t.Context(), deployment.EnvironmentID, []uuid.UUID{deployment.ID})
	require.NoError(t, err)
	require.Len(t, retirements, 1)
	require.Equal(t, retirementID, retirements[0].ID)
	require.Equal(t, first.ID, retirements[0].RevisionID)
}

func TestDeploymentRepoApplyTransitionFailsCandidateInOneTransaction(t *testing.T) {
	repos, deployment := newLifecycleRepos(t)
	revision, operation := repos.stageReadyCandidate(t, deployment)
	current := getDeployment(t, repos.deployments, deployment.ID)
	before := repos.assignmentRevision(t, deployment.EnvironmentID)
	finalizedAt := time.Now().UTC()

	clear, err := current.ControlState().ClearCandidate()
	require.NoError(t, err)
	applied, err := applyTransitionInTx(t.Context(), repos.deployments, deployment.ID, clear, biz.SubTransitions{
		FailRevision: &biz.FailRevisionCmd{RevisionID: revision.ID, FinalizedAt: finalizedAt},
		FinalizeOperation: &biz.OperationFinalization{
			OperationID: operation.ID,
			Failure:     &biz.DeploymentOperationFailure{Code: biz.DeploymentOperationFailureCodeInternalError},
			FinalizedAt: finalizedAt,
		},
	})
	require.NoError(t, err)
	require.True(t, applied)

	after := getDeployment(t, repos.deployments, deployment.ID)
	require.Nil(t, after.CandidateRevisionID)
	require.Equal(t, biz.AdmissionStateOpen, after.Admission)
	require.Equal(t, before+1, repos.assignmentRevision(t, deployment.EnvironmentID))
	stored, err := repos.revisions.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusFailed, stored.Status)
	failedOperation, err := repos.operations.Get(t.Context(), operation.ID)
	require.NoError(t, err)
	require.Equal(t, biz.DeploymentOperationStatusFailed, failedOperation.Status)
	require.Equal(t, biz.DeploymentOperationFailureCodeInternalError, *failedOperation.FailureCode)
}

func TestDeploymentRepoApplyTransitionRollsBackWhenSubTransitionFails(t *testing.T) {
	repos, deployment := newLifecycleRepos(t)
	revision, operation := repos.stageReadyCandidate(t, deployment)
	closed := repos.closeAdmission(t, deployment.ID)
	before := repos.assignmentRevision(t, deployment.EnvironmentID)
	finalizedAt := time.Now().UTC()

	commit, err := closed.ControlState().CommitCandidate()
	require.NoError(t, err)
	_, committed, err := commit.States()
	require.NoError(t, err)
	applied, err := applyTransitionInTx(t.Context(), repos.deployments, deployment.ID, commit, biz.SubTransitions{
		SucceedRevision: &biz.SucceedRevisionCmd{
			RevisionID:                  revision.ID,
			ServingAssignmentGeneration: committed.Generation,
			FinalizedAt:                 finalizedAt,
		},
		FinalizeOperation: &biz.OperationFinalization{OperationID: operation.ID, FinalizedAt: finalizedAt},
		CreateRetirement: &biz.RevisionRetirement{
			ID:           uuid.New(),
			DeploymentID: deployment.ID,
			RevisionID:   revision.ID,
			State:        appdeploy.RevisionRetirementStatePending,
		},
		RecordServingAssignmentRevision: true,
	})
	require.ErrorIs(t, err, biz.ErrInvalidArgument)
	require.False(t, applied)

	after := getDeployment(t, repos.deployments, deployment.ID)
	require.True(t, closed.ControlState().Equal(after.ControlState()))
	require.Zero(t, after.ServingAssignmentRevision)
	require.Equal(t, before, repos.assignmentRevision(t, deployment.EnvironmentID))
	stored, err := repos.revisions.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusReady, stored.Status)
	activeOperation, err := repos.operations.Get(t.Context(), operation.ID)
	require.NoError(t, err)
	require.Equal(t, biz.DeploymentOperationStatusDeploying, activeOperation.Status)
}

func TestDeploymentRepoApplyTransitionBumpsAssignmentRevisionPerRoleChange(t *testing.T) {
	repos, deployment := newLifecycleRepos(t)
	expect := func(step string, want int64) {
		t.Helper()
		require.Equal(t, want, repos.assignmentRevision(t, deployment.EnvironmentID), step)
	}
	apply := func(step string, transition biz.DeploymentTransition) {
		t.Helper()
		applied, err := applyTransitionInTx(t.Context(), repos.deployments, deployment.ID, transition, biz.SubTransitions{})
		require.NoError(t, err, step)
		require.True(t, applied, step)
	}
	expect("created", 1)

	first := newPromoteRevision(t, repos.artifacts, deployment, time.Now().UTC())
	repos.stageCandidate(t, deployment, first)
	expect("admit", 2)

	current := getDeployment(t, repos.deployments, deployment.ID)
	closeTransition, err := current.ControlState().CloseAdmission()
	require.NoError(t, err)
	apply("close does not bump", closeTransition)
	expect("close", 2)

	current = getDeployment(t, repos.deployments, deployment.ID)
	abort, err := current.ControlState().AbortClosedCandidate()
	require.NoError(t, err)
	apply("abort bumps", abort)
	expect("abort", 3)

	repos.stageReadyCandidate(t, getDeployment(t, repos.deployments, deployment.ID))
	expect("admit again", 4)
	closed := repos.closeAdmission(t, deployment.ID)
	expect("close again", 4)
	commit, err := closed.ControlState().CommitCandidate()
	require.NoError(t, err)
	apply("commit bumps", commit)
	expect("commit", 5)

	third := newPromoteRevision(t, repos.artifacts, deployment, time.Now().UTC())
	repos.stageCandidate(t, getDeployment(t, repos.deployments, deployment.ID), third)
	expect("admit third", 6)
	current = getDeployment(t, repos.deployments, deployment.ID)
	clear, err := current.ControlState().ClearCandidate()
	require.NoError(t, err)
	apply("clear bumps", clear)
	expect("clear", 7)

	undeploy := newRevision(deployment.ID, time.Now().UTC())
	repos.stageCandidate(t, getDeployment(t, repos.deployments, deployment.ID), undeploy)
	expect("admit undeploy", 8)
	closed = repos.closeAdmission(t, deployment.ID)
	expect("close undeploy", 8)
	commitUndeploy, err := closed.ControlState().CommitUndeploy()
	require.NoError(t, err)
	apply("commit undeploy bumps", commitUndeploy)
	expect("commit undeploy", 9)

	final := getDeployment(t, repos.deployments, deployment.ID)
	require.Nil(t, final.ServingRevisionID)
	require.Nil(t, final.CandidateRevisionID)
}

func TestDeploymentRepoApplyTransitionRequiresReadyEnvironmentForServingChange(t *testing.T) {
	repos, deployment := newLifecycleRepos(t)
	revision, _ := repos.stageReadyCandidate(t, deployment)
	closed := repos.closeAdmission(t, deployment.ID)
	before := repos.assignmentRevision(t, deployment.EnvironmentID)
	concrete, ok := repos.deployments.(*deploymentRepo)
	require.True(t, ok)
	_, err := concrete.client.Environment.Update().
		Where(entenvironment.ID(deployment.EnvironmentID)).
		SetStatus(appdeploy.EnvironmentStatusFailed).
		Save(t.Context())
	require.NoError(t, err)

	commit, err := closed.ControlState().CommitCandidate()
	require.NoError(t, err)
	applied, err := applyTransitionInTx(t.Context(), repos.deployments, deployment.ID, commit, biz.SubTransitions{})
	require.ErrorIs(t, err, biz.ErrEnvironmentNotReady)
	require.False(t, applied)
	after := getDeployment(t, repos.deployments, deployment.ID)
	require.True(t, closed.ControlState().Equal(after.ControlState()))
	require.Equal(t, before, repos.assignmentRevision(t, deployment.EnvironmentID))

	abort, err := closed.ControlState().AbortClosedCandidate()
	require.NoError(t, err)
	applied, err = applyTransitionInTx(t.Context(), repos.deployments, deployment.ID, abort, biz.SubTransitions{})
	require.NoError(t, err)
	require.True(t, applied)
	stored, err := repos.revisions.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusReady, stored.Status)
}

func TestDeploymentRepoLoadLifecycleSnapshot(t *testing.T) {
	repos, deployment := newLifecycleRepos(t)

	snapshot, err := repos.deployments.LoadLifecycleSnapshot(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.True(t, deployment.ControlState().Equal(snapshot.Control))
	require.Nil(t, snapshot.Candidate)
	require.Nil(t, snapshot.Operation)

	operatorID := uuid.New()
	processing := &biz.DeploymentOperation{
		ID:              uuid.New(),
		TenantID:        deployment.TenantID,
		TenantName:      "Workspace",
		OperatorType:    biz.DeploymentOperatorTypeAccount,
		OperatorID:      &operatorID,
		AppID:           deployment.AppID,
		AppName:         "App",
		EnvironmentID:   deployment.EnvironmentID,
		SourceVersionID: uuid.New(),
		Type:            biz.DeploymentOperationTypeDeploy,
		Status:          biz.DeploymentOperationStatusProcessing,
		RequestedAt:     time.Now().UTC(),
	}
	require.NoError(t, repos.operations.CreateProcessing(t.Context(), processing))
	snapshot, err = repos.deployments.LoadLifecycleSnapshot(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.Nil(t, snapshot.Candidate)
	require.NotNil(t, snapshot.Operation)
	require.Equal(t, processing.ID, snapshot.Operation.ID)
	require.Equal(t, biz.DeploymentOperationStatusProcessing, snapshot.Operation.Status)

	revision, operation := repos.stageReadyCandidate(t, deployment)
	snapshot, err = repos.deployments.LoadLifecycleSnapshot(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.NotNil(t, snapshot.Candidate)
	require.Equal(t, revision.ID, snapshot.Candidate.ID)
	require.Equal(t, appdeploy.RevisionStatusReady, snapshot.Candidate.Status)
	require.NotNil(t, snapshot.Operation)
	require.Equal(t, operation.ID, snapshot.Operation.ID)
	require.Equal(t, biz.DeploymentOperationStatusDeploying, snapshot.Operation.Status)

	concrete, ok := repos.deployments.(*deploymentRepo)
	require.True(t, ok)
	require.NoError(t, concrete.client.DeploymentRevision.DeleteOneID(revision.ID).Exec(t.Context()))
	snapshot, err = repos.deployments.LoadLifecycleSnapshot(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.NotNil(t, snapshot.Control.CandidateRevisionID)
	require.Nil(t, snapshot.Candidate)
	require.NotNil(t, snapshot.Operation)
	require.Equal(t, operation.ID, snapshot.Operation.ID)

	_, err = repos.deployments.LoadLifecycleSnapshot(t.Context(), uuid.New())
	require.ErrorIs(t, err, biz.ErrDeploymentNotFound)
}

func TestDeploymentRepoLoadLifecycleSnapshotInEnvironmentRejectsWrongEnvironment(t *testing.T) {
	repos, deployment := newLifecycleRepos(t)
	revision, operation := repos.stageReadyCandidate(t, deployment)

	snapshot, err := repos.deployments.LoadLifecycleSnapshotInEnvironment(
		t.Context(), deployment.EnvironmentID, deployment.ID)
	require.NoError(t, err)
	require.NotNil(t, snapshot.Candidate)
	require.Equal(t, revision.ID, snapshot.Candidate.ID)
	require.NotNil(t, snapshot.Operation)
	require.Equal(t, operation.ID, snapshot.Operation.ID)

	_, err = repos.deployments.LoadLifecycleSnapshotInEnvironment(t.Context(), uuid.New(), deployment.ID)
	require.ErrorIs(t, err, biz.ErrDeploymentNotFound)
}

func TestDeploymentRepoListsRecoveryTargetsInKeysetOrder(t *testing.T) {
	repos, deployment := newLifecycleRepos(t)
	now := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	orphan := newProcessingDeploymentOperation(now.Add(-20 * time.Minute))
	require.NoError(t, repos.operations.CreateProcessing(t.Context(), orphan))
	deploying := newDeployingOperationFor(t, repos.operations, deployment, now.Add(-2*time.Minute))
	recent := newProcessingDeploymentOperation(now.Add(-time.Minute))
	require.NoError(t, repos.operations.CreateProcessing(t.Context(), recent))

	scan := biz.DeploymentRecoveryScan{ProcessingBefore: now.Add(-10 * time.Minute), Limit: 10}
	targets, err := repos.deployments.ListRecoveryTargets(t.Context(), scan)
	require.NoError(t, err)
	require.Len(t, targets, 2, "a processing operation inside its window is not swept")
	require.Equal(t, orphan.ID, targets[0].OperationID)
	require.Nil(t, targets[0].DeploymentID, "the crash landed before the deployment row existed")
	require.Equal(t, deploying.ID, targets[1].OperationID)
	require.NotNil(t, targets[1].DeploymentID)
	require.Equal(t, deployment.ID, *targets[1].DeploymentID)

	scan.Limit = 1
	first, err := repos.deployments.ListRecoveryTargets(t.Context(), scan)
	require.NoError(t, err)
	require.Len(t, first, 1)
	require.Equal(t, orphan.ID, first[0].OperationID)

	scan.After = &biz.DeploymentRecoveryCursor{
		ProcessingAt: first[0].ProcessingAt,
		OperationID:  first[0].OperationID,
	}
	second, err := repos.deployments.ListRecoveryTargets(t.Context(), scan)
	require.NoError(t, err)
	require.Len(t, second, 1)
	require.Equal(t, deploying.ID, second[0].OperationID)

	scan.After = &biz.DeploymentRecoveryCursor{
		ProcessingAt: second[0].ProcessingAt,
		OperationID:  second[0].OperationID,
	}
	exhausted, err := repos.deployments.ListRecoveryTargets(t.Context(), scan)
	require.NoError(t, err)
	require.Empty(t, exhausted)
}

func TestDeploymentRepoListRecoveryTargetsRejectsInvalidScan(t *testing.T) {
	repos, _ := newLifecycleRepos(t)

	_, err := repos.deployments.ListRecoveryTargets(t.Context(), biz.DeploymentRecoveryScan{Limit: 10})
	require.ErrorIs(t, err, biz.ErrInvalidArgument)

	_, err = repos.deployments.ListRecoveryTargets(t.Context(), biz.DeploymentRecoveryScan{
		ProcessingBefore: time.Now().UTC(),
	})
	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

func TestDeploymentRepoRecordServingReportsSkipsUnchangedRows(t *testing.T) {
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	concrete, ok := deployments.(*deploymentRepo)
	require.True(t, ok)
	deployment := createDeployment(t, deployments)
	servingID := uuid.New()
	require.NoError(t, concrete.client.Deployment.UpdateOneID(deployment.ID).
		SetServingRevisionID(servingID).
		Exec(t.Context()))
	record := func(residency biz.RevisionResidency, reportedAt time.Time) {
		t.Helper()
		require.NoError(t, deployments.RecordServingObservations(
			t.Context(),
			deployment.EnvironmentID,
			reportedAt,
			[]biz.ServingObservation{{
				DeploymentID: deployment.ID,
				RevisionID:   servingID,
				Residency:    residency,
			}},
		))
	}

	firstAt := time.Now().UTC()
	record(biz.RevisionResidencyResident, firstAt)
	first := getDeployment(t, deployments, deployment.ID).ServingReport
	require.NotNil(t, first, "the first report on a never-reported row must land")
	require.Equal(t, biz.RevisionResidencyResident, first.Residency)
	require.WithinDuration(t, firstAt, first.ReportedAt, time.Second)
	firstUpdatedAt := deploymentUpdatedAt(t, concrete, deployment.ID)

	record(biz.RevisionResidencyResident, firstAt.Add(2*time.Minute))
	repeated := getDeployment(t, deployments, deployment.ID).ServingReport
	require.NotNil(t, repeated)
	require.WithinDuration(t, firstAt, repeated.ReportedAt, time.Second)
	require.Equal(t, firstUpdatedAt, deploymentUpdatedAt(t, concrete, deployment.ID))

	changedAt := firstAt.Add(5 * time.Minute)
	record(biz.RevisionResidencyLoading, changedAt)
	changed := getDeployment(t, deployments, deployment.ID).ServingReport
	require.NotNil(t, changed)
	require.Equal(t, biz.RevisionResidencyLoading, changed.Residency)
	require.WithinDuration(t, changedAt, changed.ReportedAt, time.Second)
}

func deploymentUpdatedAt(t *testing.T, repo *deploymentRepo, id uuid.UUID) time.Time {
	t.Helper()
	row, err := repo.client.Deployment.Get(t.Context(), id)
	require.NoError(t, err)
	return row.UpdatedAt
}

func TestDeploymentRepoRecordServingReportsWritesOnlyTheServingRow(t *testing.T) {
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	concrete, ok := deployments.(*deploymentRepo)
	require.True(t, ok)
	deployment := createDeployment(t, deployments)
	servingID := uuid.New()
	require.NoError(t, concrete.client.Deployment.UpdateOneID(deployment.ID).
		SetServingRevisionID(servingID).
		Exec(t.Context()))
	reportedAt := time.Now().UTC()

	require.NoError(t, deployments.RecordServingObservations(t.Context(), uuid.New(), reportedAt, []biz.ServingObservation{{
		DeploymentID: deployment.ID,
		RevisionID:   servingID,
		Residency:    biz.RevisionResidencyFailed,
	}}))
	require.NoError(t, deployments.RecordServingObservations(t.Context(), deployment.EnvironmentID, reportedAt, []biz.ServingObservation{{
		DeploymentID: deployment.ID,
		RevisionID:   uuid.New(),
		Residency:    biz.RevisionResidencyFailed,
	}}))
	require.Nil(t, getDeployment(t, deployments, deployment.ID).ServingReport)

	require.NoError(t, deployments.RecordServingObservations(t.Context(), deployment.EnvironmentID, reportedAt, []biz.ServingObservation{{
		DeploymentID: deployment.ID,
		RevisionID:   servingID,
		Residency:    biz.RevisionResidencyFailed,
		FailureStage: "graphon_load",
		Message:      "graphon refused the dsl",
	}}))
	report := getDeployment(t, deployments, deployment.ID).ServingReport
	require.NotNil(t, report)
	require.Equal(t, servingID, report.RevisionID)
	require.Equal(t, biz.RevisionResidencyFailed, report.Residency)
	require.Equal(t, "graphon_load", report.FailureStage)
	require.Equal(t, "graphon refused the dsl", report.Message)
	require.WithinDuration(t, reportedAt, report.ReportedAt, time.Second)

	recoveredAt := reportedAt.Add(45 * time.Second)
	require.NoError(t, deployments.RecordServingObservations(t.Context(), deployment.EnvironmentID, recoveredAt, []biz.ServingObservation{{
		DeploymentID: deployment.ID,
		RevisionID:   servingID,
		Residency:    biz.RevisionResidencyResident,
	}}))
	report = getDeployment(t, deployments, deployment.ID).ServingReport
	require.NotNil(t, report)
	require.Equal(t, biz.RevisionResidencyResident, report.Residency)
	require.Empty(t, report.FailureStage)
	require.Empty(t, report.Message)
	require.WithinDuration(t, recoveredAt, report.ReportedAt, time.Second)
}
