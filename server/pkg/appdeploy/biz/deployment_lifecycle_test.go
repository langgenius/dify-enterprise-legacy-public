package biz_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
)

const lifecycleStaleAfter = time.Hour

type lifecycleEventLog struct {
	mu     sync.Mutex
	events []string
}

func (l *lifecycleEventLog) append(event string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, event)
}

func (l *lifecycleEventLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.events...)
}

func (l *lifecycleEventLog) indexOf(event string) int {
	for i, recorded := range l.all() {
		if recorded == event {
			return i
		}
	}
	return -1
}

// lifecycleRouteCache is the fence seam: every invalidation bumps the route
// epoch, so bump order against the apply event proves I13, and failBumps
// injects fence outages.
type lifecycleRouteCache struct {
	*recordingRouteCache
	log       *lifecycleEventLog
	failBumps atomic.Int32
}

func (c *lifecycleRouteCache) BumpRouteEpoch(ctx context.Context, ref biz.DeploymentRef) error {
	c.log.append("bump")
	if c.failBumps.Load() > 0 {
		c.failBumps.Add(-1)
		return errors.New("redis unavailable")
	}
	return c.recordingRouteCache.BumpRouteEpoch(ctx, ref)
}

// lifecycleDeploymentRepo records writes into the shared event log and hosts
// the deterministic interference points: a stale snapshot served once, and
// gates that park a caller right before a close or an apply.
type lifecycleDeploymentRepo struct {
	biz.DeploymentRepo
	log         *lifecycleEventLog
	mu          sync.Mutex
	stale       *biz.LifecycleSnapshot
	beforeClose func()
	beforeApply func(transition biz.DeploymentTransition)
}

func (r *lifecycleDeploymentRepo) serveStaleOnce(snap biz.LifecycleSnapshot) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stale = &snap
}

func (r *lifecycleDeploymentRepo) LoadLifecycleSnapshot(ctx context.Context, deploymentID uuid.UUID) (biz.LifecycleSnapshot, error) {
	r.mu.Lock()
	stale := r.stale
	r.stale = nil
	r.mu.Unlock()
	if stale != nil {
		return *stale, nil
	}
	return r.DeploymentRepo.LoadLifecycleSnapshot(ctx, deploymentID)
}

func (r *lifecycleDeploymentRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.DeploymentTxRepo], error) {
	inner, err := r.DeploymentRepo.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &lifecycleDeploymentTxRepo{TransactionalRepository: inner, parent: r}, nil
}

type lifecycleDeploymentTxRepo struct {
	basedata.TransactionalRepository[biz.DeploymentTxRepo]
	parent *lifecycleDeploymentRepo
}

func (r *lifecycleDeploymentTxRepo) Unwrap() biz.DeploymentTxRepo {
	return &lifecycleDeploymentTx{DeploymentTxRepo: r.TransactionalRepository.Unwrap(), parent: r.parent}
}

type lifecycleDeploymentTx struct {
	biz.DeploymentTxRepo
	parent *lifecycleDeploymentRepo
}

func (r *lifecycleDeploymentTx) ApplyTransition(
	ctx context.Context,
	deploymentID uuid.UUID,
	transition biz.DeploymentTransition,
	sub biz.SubTransitions,
) (bool, error) {
	if closesAdmission(transition) {
		if hook := r.parent.beforeClose; hook != nil {
			hook()
		}
		r.parent.log.append("close")
		return r.DeploymentTxRepo.ApplyTransition(ctx, deploymentID, transition, sub)
	}
	if hook := r.parent.beforeApply; hook != nil {
		hook(transition)
	}
	r.parent.log.append("apply")
	return r.DeploymentTxRepo.ApplyTransition(ctx, deploymentID, transition, sub)
}

// closesAdmission tells transaction C from transaction D by shape: closing
// moves the admission alone, while an apply moves the roles.
func closesAdmission(transition biz.DeploymentTransition) bool {
	from, to, err := transition.States()
	if err != nil {
		return false
	}
	return from.Admission == biz.AdmissionStateOpen &&
		to.Admission == biz.AdmissionStateClosed &&
		uuidPointersEqual(from.CandidateRevisionID, to.CandidateRevisionID)
}

// commitsCandidate recognises transaction D of a deploy: the candidate becomes
// the serving revision.
func commitsCandidate(transition biz.DeploymentTransition) bool {
	from, to, err := transition.States()
	if err != nil {
		return false
	}
	return from.CandidateRevisionID != nil &&
		to.ServingRevisionID != nil &&
		*from.CandidateRevisionID == *to.ServingRevisionID
}

func uuidPointersEqual(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// ambiguousCommitArtifactRepo makes the deploy staging transaction commit and
// still report a connection error, the genuinely ambiguous outcome of section
// 8. It relies on withTx reading GetTx once for its commit handle before the
// transaction function attaches the other repositories.
type ambiguousCommitArtifactRepo struct {
	biz.ArtifactRepo
	commitErr atomic.Pointer[error]
}

func (r *ambiguousCommitArtifactRepo) armCommitError(err error) {
	r.commitErr.Store(&err)
}

func (r *ambiguousCommitArtifactRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.ArtifactTxRepo], error) {
	inner, err := r.ArtifactRepo.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &ambiguousCommitTxRepo{TransactionalRepository: inner, commitErr: &r.commitErr}, nil
}

type ambiguousCommitTxRepo struct {
	basedata.TransactionalRepository[biz.ArtifactTxRepo]
	commitErr *atomic.Pointer[error]
	handedOut atomic.Bool
}

func (r *ambiguousCommitTxRepo) GetTx() basedata.Transaction {
	tx := r.TransactionalRepository.GetTx()
	if r.handedOut.CompareAndSwap(false, true) {
		return &ambiguousCommitTx{Transaction: tx, commitErr: r.commitErr}
	}
	return tx
}

type ambiguousCommitTx struct {
	basedata.Transaction
	commitErr *atomic.Pointer[error]
}

func (t *ambiguousCommitTx) Commit() error {
	if err := t.Transaction.Commit(); err != nil {
		return err
	}
	if err := t.commitErr.Swap(nil); err != nil {
		return *err
	}
	return nil
}

type failingGetOperationRepo struct {
	biz.DeploymentOperationRepo
	getErr error
}

func (r *failingGetOperationRepo) Get(ctx context.Context, id uuid.UUID) (*biz.DeploymentOperation, error) {
	if err := r.getErr; err != nil {
		r.getErr = nil
		return nil, err
	}
	return r.DeploymentOperationRepo.Get(ctx, id)
}

type lifecycleFixture struct {
	enterprise   basedata.EnterpriseClient
	environments biz.EnvironmentRepo
	deployments  *lifecycleDeploymentRepo
	revisions    biz.DeploymentRevisionRepo
	operations   *failingGetOperationRepo
	artifacts    *ambiguousCommitArtifactRepo
	retirements  biz.RevisionRetirementRepo
	cache        *lifecycleRouteCache
	log          *lifecycleEventLog
	lifecycle    *biz.DeploymentLifecycle
	environment  *biz.Environment
	deployment   *biz.Deployment
	licenseCPU   appdeploy.MilliCPU
}

func newLifecycleFixture(t *testing.T) *lifecycleFixture {
	t.Helper()
	testData := newTestData(t)
	log := &lifecycleEventLog{}
	cache := &lifecycleRouteCache{recordingRouteCache: &recordingRouteCache{}, log: log}
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := &lifecycleDeploymentRepo{DeploymentRepo: appdeploydata.NewDeploymentRepo(testData.enterprise, nil), log: log}
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	operations := &failingGetOperationRepo{DeploymentOperationRepo: appdeploydata.NewDeploymentOperationRepo(testData.enterprise)}
	artifacts := &ambiguousCommitArtifactRepo{ArtifactRepo: appdeploydata.NewArtifactRepo(testData.enterprise)}
	apiKeys := biz.NewAPIKeyUsecase(&testAPIKeyRepo{}, environments, cache, discardLogger())
	routes := biz.NewAPITokenRouteUsecase(biz.APITokenRouteUsecaseParams{
		APIKeys:     apiKeys,
		APISettings: &testEnvironmentAPISettingRepo{},
		RouteCache:  cache,
		Logger:      discardLogger(),
	})
	lifecycle := biz.NewDeploymentLifecycle(biz.DeploymentLifecycleParams{
		Deployments: deployments,
		Revisions:   revisions,
		Operations:  operations,
		Artifacts:   artifacts,
		Runners:     appdeploydata.NewRunnerRepo(testData.enterprise),
		Routes:      routes,
		Logger:      discardLogger(),
	})
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	licenseCPU, err := appdeploy.MilliCPUFromCores(seedCPUQuota)
	require.NoError(t, err)
	return &lifecycleFixture{
		enterprise:   testData.enterprise,
		environments: environments,
		deployments:  deployments,
		revisions:    revisions,
		operations:   operations,
		artifacts:    artifacts,
		retirements:  appdeploydata.NewRevisionRetirementRepo(testData.enterprise),
		cache:        cache,
		log:          log,
		lifecycle:    lifecycle,
		environment:  environment,
		deployment:   deployment,
		licenseCPU:   licenseCPU,
	}
}

func (f *lifecycleFixture) currentDeployment(t *testing.T) *biz.Deployment {
	t.Helper()
	deployment, err := f.deployments.Get(t.Context(), f.deployment.ID)
	require.NoError(t, err)
	return deployment
}

func (f *lifecycleFixture) currentRevision(t *testing.T, id uuid.UUID) *biz.DeploymentRevision {
	t.Helper()
	revision, err := f.revisions.Get(t.Context(), id)
	require.NoError(t, err)
	return revision
}

func (f *lifecycleFixture) currentOperation(t *testing.T, id uuid.UUID) *biz.DeploymentOperation {
	t.Helper()
	operation, err := f.operations.Get(t.Context(), id)
	require.NoError(t, err)
	return operation
}

func (f *lifecycleFixture) assignmentRevision(t *testing.T) int64 {
	t.Helper()
	environment, err := f.environments.Get(t.Context(), f.environment.ID)
	require.NoError(t, err)
	return environment.AssignmentRevision
}

func (f *lifecycleFixture) newProcessingOperation(t *testing.T, operationType biz.DeploymentOperationType, requestedAt time.Time) *biz.DeploymentOperation {
	t.Helper()
	operatorID := uuid.New()
	operation := &biz.DeploymentOperation{
		ID:              uuid.New(),
		TenantID:        f.deployment.TenantID,
		TenantName:      "Workspace",
		OperatorType:    biz.DeploymentOperatorTypeAccount,
		OperatorID:      &operatorID,
		AppID:           f.deployment.AppID,
		AppName:         "app",
		EnvironmentID:   f.environment.ID,
		SourceVersionID: uuid.New(),
		Type:            operationType,
		Status:          biz.DeploymentOperationStatusProcessing,
		RequestedAt:     requestedAt,
	}
	require.NoError(t, f.operations.CreateProcessing(t.Context(), operation))
	return operation
}

func (f *lifecycleFixture) newDeployCmd(t *testing.T) (biz.StageDeployCmd, *biz.DeploymentOperation) {
	t.Helper()
	operation := f.newProcessingOperation(t, biz.DeploymentOperationTypeDeploy, time.Now().UTC())
	artifact := &appdeploy.Artifact{Kind: appdeploy.KindWorkflow, DSL: []byte("app: {}\n")}
	artifact.DSLHash = artifact.ComputeDSLHash()
	artifact.Digest = artifact.ComputeDigest()
	return biz.StageDeployCmd{
		Environment: f.environment,
		Deployment:  f.currentDeployment(t),
		Draft: biz.DeploymentDraft{
			Artifact: artifact,
			Revision: biz.DeploymentRevision{
				ID:           uuid.New(),
				DeploymentID: f.deployment.ID,
				OperationID:  operation.ID,
				Status:       appdeploy.RevisionStatusPreparing,
				Target: &biz.DeploymentTarget{
					SourceVersionID: operation.SourceVersionID,
					Kind:            appdeploy.KindWorkflow,
				},
				CreatedAt: operation.RequestedAt,
			},
		},
		Snapshot:        biz.DeploymentOperationSnapshot{EnvironmentName: &f.environment.Name},
		LicenseCPULimit: f.licenseCPU,
	}, operation
}

func (f *lifecycleFixture) stageDeploy(t *testing.T) (*biz.DeploymentRevision, *biz.DeploymentOperation) {
	t.Helper()
	cmd, operation := f.newDeployCmd(t)
	revision, err := f.lifecycle.StageDeploy(t.Context(), cmd)
	require.NoError(t, err)
	return revision, operation
}

func (f *lifecycleFixture) stageReadyDeploy(t *testing.T) (*biz.DeploymentRevision, *biz.DeploymentOperation) {
	t.Helper()
	revision, operation := f.stageDeploy(t)
	markCandidateReady(t, f.deployments, f.revisions, revision)
	return revision, operation
}

func (f *lifecycleFixture) closeAdmission(t *testing.T) {
	t.Helper()
	deployment := f.currentDeployment(t)
	transition, err := deployment.ControlState().CloseAdmission()
	require.NoError(t, err)
	require.True(t, applyDeploymentTransitionInTx(t, f.deployments, deployment.ID, transition))
}

func (f *lifecycleFixture) newUndeployCmd(t *testing.T) (biz.StageUndeployCmd, *biz.DeploymentOperation) {
	t.Helper()
	operation := f.newProcessingOperation(t, biz.DeploymentOperationTypeUndeploy, time.Now().UTC())
	return biz.StageUndeployCmd{
		Environment: f.environment,
		Deployment:  f.currentDeployment(t),
		Revision: &biz.DeploymentRevision{
			ID:           uuid.New(),
			DeploymentID: f.deployment.ID,
			OperationID:  operation.ID,
			Status:       appdeploy.RevisionStatusReady,
			CreatedAt:    operation.RequestedAt,
		},
		Snapshot:        biz.DeploymentOperationSnapshot{EnvironmentName: &f.environment.Name},
		LicenseCPULimit: f.licenseCPU,
	}, operation
}

func (f *lifecycleFixture) applyPreparationReport(t *testing.T, report biz.PreparationReceipt) (biz.LifecycleResult, error) {
	t.Helper()
	return applyPreparationReport(t, f.lifecycle, f.deployments, report)
}

func (f *lifecycleFixture) successReport(t *testing.T, revisionID uuid.UUID) biz.PreparationReceipt {
	t.Helper()
	return biz.PreparationReceipt{
		DeploymentID:         f.deployment.ID,
		RevisionID:           revisionID,
		AssignmentGeneration: f.currentDeployment(t).Generation,
	}
}

// assertLifecycleInvariants asserts the decidable subset of I1 to I9 against
// every persisted deployment of the fixture environment.
func assertLifecycleInvariants(t *testing.T, f *lifecycleFixture) {
	t.Helper()
	deployments, err := f.deployments.ListByEnvironment(t.Context(), f.environment.ID)
	require.NoError(t, err)
	for _, deployment := range deployments {
		snap, err := f.deployments.DeploymentRepo.LoadLifecycleSnapshot(t.Context(), deployment.ID)
		require.NoError(t, err)
		control := snap.Control
		require.GreaterOrEqual(t, control.Generation, int64(0))
		if control.Admission == biz.AdmissionStateClosed {
			require.NotNil(t, control.CandidateRevisionID, "I1: closed admission implies a candidate")
		}
		if control.ServingRevisionID != nil && control.CandidateRevisionID != nil {
			require.NotEqual(t, *control.ServingRevisionID, *control.CandidateRevisionID, "I2: serving and candidate differ")
		}
		if control.CandidateRevisionID != nil {
			candidate := snap.Candidate
			require.NotNil(t, candidate, "I3: candidate names a revision of this deployment")
			require.Equal(t, deployment.ID, candidate.DeploymentID, "I3")
			require.NotContains(t,
				[]appdeploy.RevisionStatus{appdeploy.RevisionStatusApplied, appdeploy.RevisionStatusFailed},
				candidate.Status, "I5: terminal revisions never hold the candidate role")
			if candidate.IsUndeploy() {
				require.Equal(t, appdeploy.RevisionStatusReady, candidate.Status, "I4: undeploy candidates are born ready")
			}
			require.NotNil(t, snap.Operation, "I9: a candidate implies an operation")
			require.Equal(t, biz.DeploymentOperationStatusDeploying, snap.Operation.Status, "I9: its operation is deploying")
		}
		if control.ServingRevisionID != nil {
			serving := f.currentRevision(t, *control.ServingRevisionID)
			require.Equal(t, deployment.ID, serving.DeploymentID, "I3")
			require.Equal(t, appdeploy.RevisionStatusApplied, serving.Status, "I6: serving is applied")
			require.False(t, serving.IsUndeploy(), "I6: serving is a deploy revision")
			require.Positive(t, serving.ServingAssignmentGeneration, "I6")
		}
	}
}

func TestLifecycleCrash0_OpOnlyRecoverRepairsOperation(t *testing.T) {
	f := newLifecycleFixture(t)
	operation := f.newProcessingOperation(t, biz.DeploymentOperationTypeDeploy, time.Now().UTC())

	young, err := f.lifecycle.Recover(t.Context(), f.deployment.ID, time.Now().UTC(), lifecycleStaleAfter)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionRetryLater, young.Disposition)
	require.Equal(t, biz.DeploymentOperationStatusProcessing, f.currentOperation(t, operation.ID).Status)

	repaired, err := f.lifecycle.Recover(t.Context(), f.deployment.ID, time.Now().UTC().Add(2*lifecycleStaleAfter), lifecycleStaleAfter)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionChanged, repaired.Disposition)
	stored := f.currentOperation(t, operation.ID)
	require.Equal(t, biz.DeploymentOperationStatusFailed, stored.Status)
	require.Equal(t, biz.DeploymentOperationFailureCodeDeploymentInterrupted, *stored.FailureCode)
	assertLifecycleInvariants(t, f)
}

func TestLifecycleCrash1_AfterAdmitWaitsThenFailsTimedOut(t *testing.T) {
	f := newLifecycleFixture(t)
	revision, operation := f.stageDeploy(t)
	before := f.assignmentRevision(t)

	waiting, err := f.lifecycle.Recover(t.Context(), f.deployment.ID, time.Now().UTC(), lifecycleStaleAfter)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionRetryLater, waiting.Disposition)
	require.Equal(t, appdeploy.RevisionStatusPreparing, f.currentRevision(t, revision.ID).Status)

	timedOut, err := f.lifecycle.Recover(t.Context(), f.deployment.ID, time.Now().UTC().Add(2*lifecycleStaleAfter), lifecycleStaleAfter)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionChanged, timedOut.Disposition)
	require.True(t, timedOut.AssignmentsChanged)
	deployment := f.currentDeployment(t)
	require.Nil(t, deployment.CandidateRevisionID)
	require.Equal(t, biz.AdmissionStateOpen, deployment.Admission)
	stored := f.currentRevision(t, revision.ID)
	require.Equal(t, appdeploy.RevisionStatusFailed, stored.Status)
	require.NotNil(t, stored.FinalizedAt)
	failedOperation := f.currentOperation(t, operation.ID)
	require.Equal(t, biz.DeploymentOperationStatusFailed, failedOperation.Status)
	require.Equal(t, biz.DeploymentOperationFailureCodeDeploymentTimeout, *failedOperation.FailureCode)
	require.Equal(t, before+1, f.assignmentRevision(t), "I11: fail bumps the assignment revision once")
	assertLifecycleInvariants(t, f)
}

func TestLifecycleCrash2_InvalidateLostDoesNotAffectAcceptance(t *testing.T) {
	f := newLifecycleFixture(t)
	cmd, operation := f.newDeployCmd(t)
	f.cache.failBumps.Store(1)

	revision, err := f.lifecycle.StageDeploy(t.Context(), cmd)
	require.NoError(t, err)
	deployment := f.currentDeployment(t)
	require.NotNil(t, deployment.CandidateRevisionID)
	require.Equal(t, revision.ID, *deployment.CandidateRevisionID)
	require.Equal(t, biz.DeploymentOperationStatusDeploying, f.currentOperation(t, operation.ID).Status)
	assertLifecycleInvariants(t, f)
}

func TestLifecycleCrash4_AfterReadyRecoverAppliesCutover(t *testing.T) {
	f := newLifecycleFixture(t)
	revision, operation := f.stageReadyDeploy(t)
	admitted := f.currentDeployment(t)

	recovered, err := f.lifecycle.Recover(t.Context(), f.deployment.ID, time.Now().UTC(), lifecycleStaleAfter)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionChanged, recovered.Disposition)
	require.True(t, recovered.AssignmentsChanged)
	deployment := f.currentDeployment(t)
	require.Equal(t, revision.ID, *deployment.ServingRevisionID)
	require.Nil(t, deployment.CandidateRevisionID)
	require.Equal(t, biz.AdmissionStateOpen, deployment.Admission)
	require.Equal(t, admitted.Generation+1, deployment.Generation, "I7: the role change advances the generation")
	require.Equal(t, f.assignmentRevision(t), deployment.ServingAssignmentRevision, "I10: apply records the serving assignment revision")
	stored := f.currentRevision(t, revision.ID)
	require.Equal(t, appdeploy.RevisionStatusApplied, stored.Status)
	require.Equal(t, deployment.Generation, stored.ServingAssignmentGeneration)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, f.currentOperation(t, operation.ID).Status)
	bump := f.log.indexOf("bump")
	apply := f.log.indexOf("apply")
	require.GreaterOrEqual(t, bump, 0, "the strict fence ran")
	require.Greater(t, apply, bump, "I13: the fence commits before the apply")
	assertLifecycleInvariants(t, f)
}

func TestLifecycleCrash5_AfterCloseRecoverRedoesFenceAndApplies(t *testing.T) {
	f := newLifecycleFixture(t)
	revision, operation := f.stageReadyDeploy(t)
	f.closeAdmission(t)
	bumpsBefore := len(f.log.all())

	recovered, err := f.lifecycle.Recover(t.Context(), f.deployment.ID, time.Now().UTC(), lifecycleStaleAfter)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionChanged, recovered.Disposition)
	events := f.log.all()[bumpsBefore:]
	require.Contains(t, events, "bump", "R4 redoes the fence")
	require.Contains(t, events, "apply")
	deployment := f.currentDeployment(t)
	require.Equal(t, revision.ID, *deployment.ServingRevisionID)
	require.Equal(t, biz.AdmissionStateOpen, deployment.Admission)
	require.Equal(t, appdeploy.RevisionStatusApplied, f.currentRevision(t, revision.ID).Status)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, f.currentOperation(t, operation.ID).Status)
	assertLifecycleInvariants(t, f)
}

func TestLifecycleCrash6_FenceFailureBlocksApplyThenConverges(t *testing.T) {
	f := newLifecycleFixture(t)
	revision, operation := f.stageReadyDeploy(t)
	f.cache.failBumps.Store(1)

	_, err := f.applyPreparationReport(t, f.successReport(t, revision.ID))
	require.ErrorContains(t, err, "redis unavailable")
	deployment := f.currentDeployment(t)
	require.Equal(t, biz.AdmissionStateClosed, deployment.Admission)
	require.Equal(t, revision.ID, *deployment.CandidateRevisionID)
	require.Equal(t, appdeploy.RevisionStatusReady, f.currentRevision(t, revision.ID).Status)
	require.NotContains(t, f.log.all(), "apply", "I13: no apply lands behind a failed fence")

	retried, err := f.applyPreparationReport(t, f.successReport(t, revision.ID))
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionChanged, retried.Disposition)
	require.True(t, retried.AssignmentsChanged)
	deployment = f.currentDeployment(t)
	require.Equal(t, revision.ID, *deployment.ServingRevisionID)
	require.Equal(t, biz.AdmissionStateOpen, deployment.Admission)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, f.currentOperation(t, operation.ID).Status)
	assertLifecycleInvariants(t, f)
}

func TestLifecycleCrash7_ApplyRaceClassifiesAlreadyDone(t *testing.T) {
	f := newLifecycleFixture(t)
	revision, _ := f.stageReadyDeploy(t)
	f.closeAdmission(t)
	stale, err := f.deployments.DeploymentRepo.LoadLifecycleSnapshot(t.Context(), f.deployment.ID)
	require.NoError(t, err)

	first, err := f.lifecycle.AdvanceCutover(t.Context(), f.deployment.ID)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionChanged, first.Disposition)
	after := f.assignmentRevision(t)

	f.deployments.serveStaleOnce(stale)
	raced, err := f.lifecycle.AdvanceCutover(t.Context(), f.deployment.ID)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionAlreadyDone, raced.Disposition)
	require.False(t, raced.AssignmentsChanged)
	require.Equal(t, after, f.assignmentRevision(t), "a missed CAS writes nothing")
	deployment := f.currentDeployment(t)
	require.Equal(t, revision.ID, *deployment.ServingRevisionID)
	assertLifecycleInvariants(t, f)
}

func TestLifecycleAmbiguity_CommittedTxReportedError_AcceptsWithEffects(t *testing.T) {
	f := newLifecycleFixture(t)
	cmd, operation := f.newDeployCmd(t)
	f.artifacts.armCommitError(errors.New("connection reset during commit"))

	revision, err := f.lifecycle.StageDeploy(t.Context(), cmd)
	require.NoError(t, err)
	require.Nil(t, f.artifacts.commitErr.Load(), "the commit error fired, so the acceptance came from the resolve")
	deployment := f.currentDeployment(t)
	require.NotNil(t, deployment.CandidateRevisionID)
	require.Equal(t, revision.ID, *deployment.CandidateRevisionID)
	require.Equal(t, biz.DeploymentOperationStatusDeploying, f.currentOperation(t, operation.ID).Status)
	require.Contains(t, f.log.all(), "bump", "post-accept invalidation must run on an ambiguous acceptance")
	assertLifecycleInvariants(t, f)
}

func TestLifecycleAmbiguity_OperationDeploying_AcceptsWithEffects(t *testing.T) {
	f := newLifecycleFixture(t)
	cmd, operation := f.newDeployCmd(t)
	require.NoError(t, f.operations.MarkDeploying(t.Context(), biz.MarkDeploymentOperationDeployingCmd{
		ID:        operation.ID,
		Snapshot:  cmd.Snapshot,
		StartedAt: operation.RequestedAt,
	}))
	stagingErr := errors.New("staging transaction failed")
	failing := &failingAdmitCandidateRepo{DeploymentRepo: f.deployments, err: stagingErr}
	lifecycle := f.lifecycleWithDeployments(failing)

	revision, err := lifecycle.StageDeploy(t.Context(), cmd)
	require.NoError(t, err)
	require.Equal(t, cmd.Draft.Revision.ID, revision.ID)
	require.Contains(t, f.log.all(), "bump", "post-accept invalidation must run when the resolve finds DEPLOYING")
}

func TestLifecycleAmbiguity_OperationSucceeded_ReturnsAccepted(t *testing.T) {
	f := newLifecycleFixture(t)
	cmd, operation := f.newDeployCmd(t)
	require.NoError(t, f.operations.MarkDeploying(t.Context(), biz.MarkDeploymentOperationDeployingCmd{
		ID:        operation.ID,
		Snapshot:  cmd.Snapshot,
		StartedAt: operation.RequestedAt,
	}))
	require.NoError(t, succeedDeploymentOperationInTx(t.Context(), f.operations, biz.FinalizeDeploymentOperationCmd{
		ID:          operation.ID,
		FinalizedAt: time.Now().UTC(),
	}))

	revision, err := f.lifecycle.StageDeploy(t.Context(), cmd)
	require.NoError(t, err)
	require.Equal(t, cmd.Draft.Revision.ID, revision.ID)
}

func TestLifecycleAmbiguity_OperationFailed_ReturnsBusinessFailure(t *testing.T) {
	f := newLifecycleFixture(t)
	cmd, operation := f.newDeployCmd(t)
	failure := biz.DeploymentOperationFailure{Code: biz.DeploymentOperationFailureCodeVersionUnavailable}
	require.NoError(t, f.operations.FailProcessing(t.Context(), biz.FinalizeDeploymentOperationCmd{
		ID:          operation.ID,
		Failure:     &failure,
		FinalizedAt: time.Now().UTC(),
	}))

	revision, err := f.lifecycle.StageDeploy(t.Context(), cmd)
	require.Nil(t, revision)
	deploymentFailure, ok := biz.AsDeploymentFailure(err)
	require.True(t, ok)
	require.Equal(t, biz.DeploymentOperationFailureCodeVersionUnavailable, deploymentFailure.Code())
}

func TestLifecycleAmbiguity_OperationProcessing_ReturnsStagingError(t *testing.T) {
	f := newLifecycleFixture(t)
	cmd, operation := f.newDeployCmd(t)
	stagingErr := errors.New("staging transaction failed")
	lifecycle := f.lifecycleWithDeployments(&failingAdmitCandidateRepo{DeploymentRepo: f.deployments, err: stagingErr})

	revision, err := lifecycle.StageDeploy(t.Context(), cmd)
	require.Nil(t, revision)
	require.ErrorIs(t, err, stagingErr)
	_, isBusinessFailure := biz.AsDeploymentFailure(err)
	require.False(t, isBusinessFailure)
	require.Equal(t, biz.DeploymentOperationStatusProcessing, f.currentOperation(t, operation.ID).Status,
		"finalizing a pre-admission failure belongs to the usecase")
}

func TestLifecycleAmbiguity_OperationUnreadable_DoesNotOverwriteState(t *testing.T) {
	f := newLifecycleFixture(t)
	cmd, operation := f.newDeployCmd(t)
	stagingErr := errors.New("staging transaction failed")
	lifecycle := f.lifecycleWithDeployments(&failingAdmitCandidateRepo{DeploymentRepo: f.deployments, err: stagingErr})
	f.operations.getErr = errors.New("operation store unreachable")

	revision, err := lifecycle.StageDeploy(t.Context(), cmd)
	require.Nil(t, revision)
	require.ErrorIs(t, err, stagingErr)
	require.ErrorContains(t, err, "outcome unknown")
	require.Equal(t, biz.DeploymentOperationStatusProcessing, f.currentOperation(t, operation.ID).Status,
		"an unknown outcome overwrites nothing")
}

func (f *lifecycleFixture) lifecycleWithDeployments(deployments biz.DeploymentRepo) *biz.DeploymentLifecycle {
	apiKeys := biz.NewAPIKeyUsecase(&testAPIKeyRepo{}, f.environments, f.cache, discardLogger())
	routes := biz.NewAPITokenRouteUsecase(biz.APITokenRouteUsecaseParams{
		APIKeys:     apiKeys,
		APISettings: &testEnvironmentAPISettingRepo{},
		RouteCache:  f.cache,
		Logger:      discardLogger(),
	})
	return biz.NewDeploymentLifecycle(biz.DeploymentLifecycleParams{
		Deployments: deployments,
		Revisions:   f.revisions,
		Operations:  f.operations,
		Artifacts:   f.artifacts,
		Runners:     appdeploydata.NewRunnerRepo(f.enterprise),
		Routes:      routes,
		Logger:      discardLogger(),
	})
}

func TestLifecycleStageUndeploy_CompletesInline(t *testing.T) {
	f := newLifecycleFixture(t)
	serving, _ := f.stageReadyDeploy(t)
	_, err := f.lifecycle.AdvanceCutover(t.Context(), f.deployment.ID)
	require.NoError(t, err)
	servingGeneration := f.currentRevision(t, serving.ID).ServingAssignmentGeneration

	cmd, operation := f.newUndeployCmd(t)
	revision, err := f.lifecycle.StageUndeploy(t.Context(), cmd)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusApplied, revision.Status)
	require.NotNil(t, revision.FinalizedAt)
	deployment := f.currentDeployment(t)
	require.Nil(t, deployment.ServingRevisionID)
	require.Nil(t, deployment.CandidateRevisionID)
	require.Equal(t, biz.AdmissionStateOpen, deployment.Admission)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, f.currentOperation(t, operation.ID).Status)
	retirements, err := f.retirements.ListByDeploymentIDs(t.Context(), f.environment.ID, []uuid.UUID{f.deployment.ID})
	require.NoError(t, err)
	require.Len(t, retirements, 1, "I10: the outgoing serving revision is retired")
	require.Equal(t, serving.ID, retirements[0].RevisionID)
	require.Equal(t, servingGeneration, retirements[0].AssignmentGeneration)
	assertLifecycleInvariants(t, f)
}

func TestLifecycleStageUndeploy_InlineCutoverFailureReturnsAccepted(t *testing.T) {
	f := newLifecycleFixture(t)
	serving, _ := f.stageReadyDeploy(t)
	_, err := f.lifecycle.AdvanceCutover(t.Context(), f.deployment.ID)
	require.NoError(t, err)

	cmd, operation := f.newUndeployCmd(t)
	f.cache.failBumps.Store(2)
	revision, err := f.lifecycle.StageUndeploy(t.Context(), cmd)
	require.NoError(t, err, "an accepted undeploy never surfaces an inline cutover failure")
	require.Equal(t, appdeploy.RevisionStatusReady, revision.Status)
	require.Nil(t, revision.FinalizedAt)
	deployment := f.currentDeployment(t)
	require.Equal(t, serving.ID, *deployment.ServingRevisionID)
	require.Equal(t, revision.ID, *deployment.CandidateRevisionID)
	require.Equal(t, biz.AdmissionStateClosed, deployment.Admission)

	recovered, err := f.lifecycle.Recover(t.Context(), f.deployment.ID, time.Now().UTC(), lifecycleStaleAfter)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionChanged, recovered.Disposition)
	deployment = f.currentDeployment(t)
	require.Nil(t, deployment.ServingRevisionID)
	require.Nil(t, deployment.CandidateRevisionID)
	require.Equal(t, appdeploy.RevisionStatusApplied, f.currentRevision(t, revision.ID).Status)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, f.currentOperation(t, operation.ID).Status)
	assertLifecycleInvariants(t, f)
}

// A recovery scan can finish the cutover the request staged before the request
// gets to it. The undeploy is done either way, so the response must carry the
// applied revision rather than the staged one.
func TestLifecycleStageUndeploy_InlineCutoverAlreadyDoneRereadsRevision(t *testing.T) {
	f := newLifecycleFixture(t)
	f.stageReadyDeploy(t)
	_, err := f.lifecycle.AdvanceCutover(t.Context(), f.deployment.ID)
	require.NoError(t, err)

	cmd, operation := f.newUndeployCmd(t)
	f.cache.failBumps.Store(2)
	staged, err := f.lifecycle.StageUndeploy(t.Context(), cmd)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusReady, staged.Status, "the inline cutover stopped at the fence")
	recovered, err := f.lifecycle.Recover(t.Context(), f.deployment.ID, time.Now().UTC(), lifecycleStaleAfter)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionChanged, recovered.Disposition)

	result, err := f.lifecycle.StageUndeploy(t.Context(), cmd)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusApplied, result.Status)
	require.NotNil(t, result.FinalizedAt)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, f.currentOperation(t, operation.ID).Status)
	deployment := f.currentDeployment(t)
	require.Nil(t, deployment.ServingRevisionID)
	require.Nil(t, deployment.CandidateRevisionID)
	assertLifecycleInvariants(t, f)
}

func TestLifecycleReport_StaleGenerationIsIgnored(t *testing.T) {
	f := newLifecycleFixture(t)
	revision, _ := f.stageDeploy(t)

	report := f.successReport(t, revision.ID)
	report.AssignmentGeneration--
	result, err := f.applyPreparationReport(t, report)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionIgnoredStale, result.Disposition)
	require.False(t, result.AssignmentsChanged)
	require.Equal(t, appdeploy.RevisionStatusPreparing, f.currentRevision(t, revision.ID).Status)
	assertLifecycleInvariants(t, f)
}

func TestLifecycleReport_FailureFinalizesRevisionAndOperationTogether(t *testing.T) {
	f := newLifecycleFixture(t)
	revision, operation := f.stageDeploy(t)
	before := f.assignmentRevision(t)

	kind := appdeploy.PreparationFailureRevisionInvalid
	report := f.successReport(t, revision.ID)
	report.Failure = &kind
	report.FailureMessage = "graphon_load: worker exited"
	result, err := f.applyPreparationReport(t, report)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionChanged, result.Disposition)
	require.True(t, result.AssignmentsChanged)
	stored := f.currentRevision(t, revision.ID)
	require.Equal(t, appdeploy.RevisionStatusFailed, stored.Status)
	failedOperation := f.currentOperation(t, operation.ID)
	require.Equal(t, biz.DeploymentOperationStatusFailed, failedOperation.Status)
	require.Equal(t, biz.DeploymentOperationFailureCodeVersionNotDeployable, *failedOperation.FailureCode)
	require.Equal(t, "graphon_load: worker exited", *failedOperation.FailureMessage)
	require.Equal(t, *stored.FinalizedAt, *failedOperation.FinalizedAt, "I11: one transaction, one timestamp")
	require.Equal(t, before+1, f.assignmentRevision(t))

	duplicate := f.successReport(t, revision.ID)
	duplicate.Failure = &kind
	replay, err := f.applyPreparationReport(t, duplicate)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionIgnoredStale, replay.Disposition)
	assertLifecycleInvariants(t, f)
}

func TestLifecycleDuel_ApplyVsFailCandidate_ExactlyOneChanged(t *testing.T) {
	f := newLifecycleFixture(t)
	revision, operation := f.stageReadyDeploy(t)
	f.closeAdmission(t)
	generation := f.currentDeployment(t).Generation

	reached := make(chan struct{})
	release := make(chan struct{})
	var gateOnce sync.Once
	f.deployments.beforeApply = func(transition biz.DeploymentTransition) {
		if !commitsCandidate(transition) {
			return
		}
		gateOnce.Do(func() {
			close(reached)
			<-release
		})
	}
	type cutoverOutcome struct {
		result biz.LifecycleResult
		err    error
	}
	cutoverDone := make(chan cutoverOutcome, 1)
	go func() {
		result, err := f.lifecycle.AdvanceCutover(context.Background(), f.deployment.ID)
		cutoverDone <- cutoverOutcome{result: result, err: err}
	}()
	<-reached

	failed, err := f.lifecycle.FailCandidate(t.Context(), biz.CandidateFailure{
		DeploymentID:         f.deployment.ID,
		RevisionID:           revision.ID,
		AssignmentGeneration: generation,
		Failure:              biz.DeploymentOperationFailure{Code: biz.DeploymentOperationFailureCodeRuntimeUnavailable},
	})
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionChanged, failed.Disposition)
	close(release)
	cutover := <-cutoverDone
	require.NoError(t, cutover.err)

	require.Equal(t, biz.LifecycleDispositionAlreadyDone, cutover.result.Disposition)
	require.False(t, cutover.result.AssignmentsChanged)
	deployment := f.currentDeployment(t)
	require.Nil(t, deployment.ServingRevisionID)
	require.Nil(t, deployment.CandidateRevisionID)
	require.Equal(t, appdeploy.RevisionStatusFailed, f.currentRevision(t, revision.ID).Status)
	require.Equal(t, biz.DeploymentOperationStatusFailed, f.currentOperation(t, operation.ID).Status)
	assertLifecycleInvariants(t, f)
}

func TestLifecycleDuel_RecoverVsReport_NoDoubleAdvance(t *testing.T) {
	f := newLifecycleFixture(t)
	revision, operation := f.stageReadyDeploy(t)
	report := f.successReport(t, revision.ID)
	before := f.assignmentRevision(t)

	reached := make(chan struct{})
	release := make(chan struct{})
	var closeCalls atomic.Int32
	f.deployments.beforeClose = func() {
		if closeCalls.Add(1) == 1 {
			close(reached)
			<-release
		}
	}
	type recoverOutcome struct {
		result biz.RecoveryResult
		err    error
	}
	recoverDone := make(chan recoverOutcome, 1)
	go func() {
		result, err := f.lifecycle.Recover(context.Background(), f.deployment.ID, time.Now().UTC(), lifecycleStaleAfter)
		recoverDone <- recoverOutcome{result: result, err: err}
	}()
	<-reached

	applied, err := f.applyPreparationReport(t, report)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionChanged, applied.Disposition)
	require.True(t, applied.AssignmentsChanged)
	close(release)
	recovered := <-recoverDone
	require.NoError(t, recovered.err)

	require.Equal(t, biz.LifecycleDispositionAlreadyDone, recovered.result.Disposition)
	require.False(t, recovered.result.AssignmentsChanged)
	require.Equal(t, before+1, f.assignmentRevision(t), "exactly one apply bumped the assignment revision")
	require.Equal(t, appdeploy.RevisionStatusApplied, f.currentRevision(t, revision.ID).Status)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, f.currentOperation(t, operation.ID).Status)
	assertLifecycleInvariants(t, f)
}

func TestLifecycleDuel_DoubleRecoverIsIdempotent(t *testing.T) {
	f := newLifecycleFixture(t)
	revision, _ := f.stageReadyDeploy(t)
	before := f.assignmentRevision(t)

	reached := make(chan struct{})
	release := make(chan struct{})
	var applyCalls atomic.Int32
	f.deployments.beforeApply = func(transition biz.DeploymentTransition) {
		if !commitsCandidate(transition) {
			return
		}
		if applyCalls.Add(1) == 1 {
			close(reached)
			<-release
		}
	}
	type recoverOutcome struct {
		result biz.RecoveryResult
		err    error
	}
	firstDone := make(chan recoverOutcome, 1)
	go func() {
		result, err := f.lifecycle.Recover(context.Background(), f.deployment.ID, time.Now().UTC(), lifecycleStaleAfter)
		firstDone <- recoverOutcome{result: result, err: err}
	}()
	<-reached

	second, err := f.lifecycle.Recover(t.Context(), f.deployment.ID, time.Now().UTC(), lifecycleStaleAfter)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionChanged, second.Disposition)
	close(release)
	first := <-firstDone
	require.NoError(t, first.err)

	require.Equal(t, biz.LifecycleDispositionAlreadyDone, first.result.Disposition)
	require.Equal(t, before+1, f.assignmentRevision(t), "the duel bumps the assignment revision once")
	deployment := f.currentDeployment(t)
	require.Equal(t, revision.ID, *deployment.ServingRevisionID)
	require.Nil(t, deployment.CandidateRevisionID)
	assertLifecycleInvariants(t, f)
}

func TestLifecycleReport_SuccessAppliesAndReplayIsIgnored(t *testing.T) {
	f := newLifecycleFixture(t)
	revision, operation := f.stageDeploy(t)
	report := f.successReport(t, revision.ID)

	applied, err := f.applyPreparationReport(t, report)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionChanged, applied.Disposition)
	require.True(t, applied.AssignmentsChanged)
	deployment := f.currentDeployment(t)
	require.Equal(t, revision.ID, *deployment.ServingRevisionID)
	require.Nil(t, deployment.CandidateRevisionID)
	require.Equal(t, biz.AdmissionStateOpen, deployment.Admission)
	stored := f.currentRevision(t, revision.ID)
	require.Equal(t, appdeploy.RevisionStatusApplied, stored.Status)
	require.NotNil(t, stored.FinalizedAt)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, f.currentOperation(t, operation.ID).Status)
	require.Equal(t, appdeploy.DeploymentStatusRunning, deployment.Status(stored.Projection(), nil))

	replay, err := f.applyPreparationReport(t, report)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionIgnoredStale, replay.Disposition)
	require.Equal(t, revision.ID, *f.currentDeployment(t).ServingRevisionID)
	assertLifecycleInvariants(t, f)
}

func TestLifecycleReport_WrongDeploymentIsIgnored(t *testing.T) {
	f := newLifecycleFixture(t)
	revision, _ := f.stageDeploy(t)
	markCandidateReady(t, f.deployments, f.revisions, revision)
	other := createDeployment(t, f.deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: f.environment.ID})

	result, err := f.applyPreparationReport(t, biz.PreparationReceipt{
		DeploymentID:         other.ID,
		RevisionID:           revision.ID,
		AssignmentGeneration: other.Generation,
	})
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionIgnoredStale, result.Disposition)
	deployment := f.currentDeployment(t)
	require.Nil(t, deployment.ServingRevisionID)
	require.Equal(t, revision.ID, *deployment.CandidateRevisionID)
	require.Equal(t, appdeploy.RevisionStatusReady, f.currentRevision(t, revision.ID).Status)
	assertLifecycleInvariants(t, f)
}

func TestLifecycleReport_DeletingEnvironmentDoesNotApply(t *testing.T) {
	f := newLifecycleFixture(t)
	revision, _ := f.stageReadyDeploy(t)
	report := f.successReport(t, revision.ID)
	require.NoError(t, f.environments.CASStatus(
		t.Context(),
		f.environment.ID,
		f.environment.Version,
		appdeploy.EnvironmentStatusDeleting,
		"deleting",
		nil,
	))

	_, err := f.applyPreparationReport(t, report)
	require.ErrorIs(t, err, biz.ErrEnvironmentNotReady)
	deployment := f.currentDeployment(t)
	require.Nil(t, deployment.ServingRevisionID)
	require.Equal(t, revision.ID, *deployment.CandidateRevisionID)
	require.Equal(t, appdeploy.RevisionStatusReady, f.currentRevision(t, revision.ID).Status)
}

func TestLifecycleReport_ResumesReadyCutover(t *testing.T) {
	for _, phase := range []string{"open candidate", "closed candidate"} {
		t.Run(phase, func(t *testing.T) {
			f := newLifecycleFixture(t)
			revision, operation := f.stageReadyDeploy(t)
			if phase != "open candidate" {
				f.closeAdmission(t)
			}

			result, err := f.applyPreparationReport(t, f.successReport(t, revision.ID))
			require.NoError(t, err)
			require.Equal(t, biz.LifecycleDispositionChanged, result.Disposition)
			deployment := f.currentDeployment(t)
			require.Equal(t, revision.ID, *deployment.ServingRevisionID)
			require.Nil(t, deployment.CandidateRevisionID)
			require.Equal(t, biz.AdmissionStateOpen, deployment.Admission)
			require.NotNil(t, f.currentRevision(t, revision.ID).FinalizedAt)
			require.Equal(t, biz.DeploymentOperationStatusSucceeded, f.currentOperation(t, operation.ID).Status)
			assertLifecycleInvariants(t, f)
		})
	}
}

func TestLifecycleReport_KeepsRunnerMessageOrDefaultText(t *testing.T) {
	tests := map[string]struct {
		reported string
		want     string
	}{
		"runner reported one": {
			reported: "graphon_load: worker exited: no module named 'foo'",
			want:     "graphon_load: worker exited: no module named 'foo'",
		},
		// An older runner sends the kind alone, and the operation still has to
		// say something.
		"runner reported none": {
			reported: "",
			want:     "the requested version cannot be deployed",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := newLifecycleFixture(t)
			revision, operation := f.stageDeploy(t)
			kind := appdeploy.PreparationFailureRevisionInvalid
			report := f.successReport(t, revision.ID)
			report.Failure = &kind
			report.FailureMessage = tt.reported

			_, err := f.applyPreparationReport(t, report)
			require.NoError(t, err)
			stored := f.currentOperation(t, operation.ID)
			require.Equal(t, biz.DeploymentOperationStatusFailed, stored.Status)
			require.Equal(t, biz.DeploymentOperationFailureCodeVersionNotDeployable, *stored.FailureCode)
			require.Equal(t, tt.want, stored.FailureText())
		})
	}
}
