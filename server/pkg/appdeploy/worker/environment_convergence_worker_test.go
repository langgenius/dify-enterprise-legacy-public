package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
)

// convergenceCPUQuota is deliberately far out of reach: the license bound is
// consulted on every create, and a sweep test should never trip over it.
const convergenceCPUQuota = 1_000_000

type convergenceWorkerEnvironmentRepo struct {
	biz.EnvironmentRepo

	mu                 sync.Mutex
	environment        *biz.Environment
	panicOnRecovery    bool
	recoveryCalls      int
	recoveryStarted    chan struct{}
	convergenceStarted chan struct{}
}

func (r *convergenceWorkerEnvironmentRepo) ListUnfinished(context.Context) ([]*biz.Environment, error) {
	r.mu.Lock()
	r.recoveryCalls++
	panicOnRecovery := r.panicOnRecovery
	r.mu.Unlock()
	tryNotify(r.recoveryStarted)
	if panicOnRecovery {
		panic("recovery panic")
	}
	return nil, nil
}

func (r *convergenceWorkerEnvironmentRepo) ListReadyEnvironmentIDs(context.Context) ([]uuid.UUID, error) {
	tryNotify(r.convergenceStarted)
	return nil, nil
}

func (r *convergenceWorkerEnvironmentRepo) Get(context.Context, uuid.UUID) (*biz.Environment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.environment == nil {
		return nil, biz.ErrEnvironmentNotFound
	}
	return r.environment, nil
}

func (r *convergenceWorkerEnvironmentRepo) setRecoveryPanic(panicOnRecovery bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.panicOnRecovery = panicOnRecovery
}

func (r *convergenceWorkerEnvironmentRepo) recoveryCallCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.recoveryCalls
}

type convergenceWorkerProvisioner struct {
	reconciled chan struct{}

	mu             sync.Mutex
	err            error
	reconcileCalls int
	runnerCalls    int
	// hangCalls is how many leading ReconcileEnvironment calls block until their
	// context expires.
	hangCalls    int
	blockRunners chan struct{}
}

func (*convergenceWorkerProvisioner) Backend() appdeploy.EnvironmentBackend {
	return appdeploy.EnvironmentBackendKubernetes
}

func (*convergenceWorkerProvisioner) CheckEnvironmentAccess(context.Context, biz.EnvironmentSpec) error {
	return nil
}

func (p *convergenceWorkerProvisioner) ReconcileEnvironment(ctx context.Context, _ biz.EnvironmentSpec) error {
	p.mu.Lock()
	p.reconcileCalls++
	hang := p.hangCalls > 0
	if hang {
		p.hangCalls--
	}
	err := p.err
	p.mu.Unlock()
	if hang {
		<-ctx.Done()
		return ctx.Err()
	}
	return err
}

func (*convergenceWorkerProvisioner) TeardownEnvironment(context.Context, biz.EnvironmentSpec) error {
	return nil
}

func (*convergenceWorkerProvisioner) TestConnection(context.Context, biz.EnvironmentSpec) (biz.ConnectionResult, error) {
	return biz.ConnectionResult{OK: true}, nil
}

func (p *convergenceWorkerProvisioner) ReconcileRunners(context.Context, biz.EnvironmentSpec) error {
	p.mu.Lock()
	err := p.err
	p.runnerCalls++
	block := p.blockRunners
	p.mu.Unlock()
	tryNotify(p.reconciled)
	if block != nil {
		<-block
	}
	return err
}

func (p *convergenceWorkerProvisioner) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reconcileCalls
}

func (p *convergenceWorkerProvisioner) runnerCallCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.runnerCalls
}

func newConvergenceIsolatedReconciler(
	t *testing.T,
	repo biz.EnvironmentRepo,
	provisioner *convergenceWorkerProvisioner,
) *biz.IsolatedRunnerReconciler {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return biz.NewIsolatedRunnerReconciler(
		repo,
		biz.IsolatedRunnerProvisioners{provisioner.Backend(): provisioner},
		biz.NewDeploymentProvisionFailureRecorder(nil, nil, logger),
		logger,
	)
}

func newEnvironmentConvergenceWorker(
	t *testing.T,
	repo biz.EnvironmentRepo,
	isolated *biz.IsolatedRunnerReconciler,
) *EnvironmentConvergenceWorker {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewEnvironmentConvergenceWorker(
		biz.NewEnvironmentQueryUsecase(repo, biz.EnvironmentPlacement{}),
		biz.NewEnvironmentReconciler(repo, nil, nil, logger),
		nil,
		isolated,
		logger,
	)
}

// newEnvironmentSweepWorker wires the worker over real repositories so the
// sweeps can be run against seeded environments.
func newEnvironmentSweepWorker(
	t *testing.T,
	provisioner *convergenceWorkerProvisioner,
) (*EnvironmentConvergenceWorker, biz.EnvironmentRepo) {
	t.Helper()
	repos := mustNewWorkerTestRepos()
	t.Cleanup(func() {
		if err := repos.close(); err != nil {
			t.Errorf("close worker test database: %v", err)
		}
	})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	isolated := biz.NewIsolatedRunnerReconciler(
		repos.environments,
		biz.IsolatedRunnerProvisioners{provisioner.Backend(): provisioner},
		biz.NewDeploymentProvisionFailureRecorder(nil, nil, logger),
		logger,
	)
	worker := NewEnvironmentConvergenceWorker(
		biz.NewEnvironmentQueryUsecase(repos.environments, biz.EnvironmentPlacement{}),
		biz.NewEnvironmentReconciler(
			repos.environments,
			repos.runners,
			biz.EnvironmentProvisioners{provisioner.Backend(): provisioner},
			logger,
		),
		nil,
		isolated,
		logger,
	)
	return worker, repos.environments
}

func seedConvergenceEnvironment(
	t *testing.T,
	repo biz.EnvironmentRepo,
	status appdeploy.EnvironmentStatus,
	mode appdeploy.EnvironmentMode,
) uuid.UUID {
	t.Helper()
	quota, err := appdeploy.MilliCPUFromCores(convergenceCPUQuota)
	require.NoError(t, err)
	pool, err := appdeploy.MilliCPUFromCores(1)
	require.NoError(t, err)
	now := time.Now().UTC()
	environment := &biz.Environment{
		ID:                 uuid.New(),
		Name:               "env-" + uuid.NewString(),
		Mode:               mode,
		Backend:            appdeploy.EnvironmentBackendKubernetes,
		Namespace:          "dify-" + uuid.NewString(),
		CPUPool:            pool,
		Status:             status,
		AssignmentRevision: 1,
		Version:            1,
		CreatedBy:          uuid.New(),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, tx biz.EnvironmentTxRepo) error {
		return tx.Create(ctx, environment, quota)
	}))
	return environment.ID
}

func tryNotify(ch chan<- struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func waitForWorker(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("worker did not run")
	}
}

func stopEnvironmentConvergenceWorker(t *testing.T, worker *EnvironmentConvergenceWorker) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	worker.requestStop()
	if err := worker.wait(ctx); err != nil {
		t.Fatalf("stop worker: %v", err)
	}
}

func TestEnvironmentConvergenceWorker_StartRunsRecoveryAndRunnerConvergence(t *testing.T) {
	repo := &convergenceWorkerEnvironmentRepo{
		recoveryStarted:    make(chan struct{}, 1),
		convergenceStarted: make(chan struct{}, 1),
	}
	worker := newEnvironmentConvergenceWorker(t, repo, nil)
	if got, want := worker.recoveryInterval, time.Minute; got != want {
		t.Fatalf("recovery interval = %s, want %s", got, want)
	}
	if got, want := worker.runnerConvergenceInterval, 30*time.Minute; got != want {
		t.Fatalf("runner convergence interval = %s, want %s", got, want)
	}

	worker.Start(context.Background())
	waitForWorker(t, repo.recoveryStarted)
	waitForWorker(t, repo.convergenceStarted)
	stopEnvironmentConvergenceWorker(t, worker)
}

func TestEnvironmentConvergenceWorker_PokeConvergesIsolatedRunners(t *testing.T) {
	environmentID := uuid.New()
	repo := &convergenceWorkerEnvironmentRepo{
		environment: &biz.Environment{
			ID:      environmentID,
			Mode:    appdeploy.EnvironmentModeIsolated,
			Backend: appdeploy.EnvironmentBackendKubernetes,
			Status:  appdeploy.EnvironmentStatusReady,
		},
		recoveryStarted:    make(chan struct{}, 1),
		convergenceStarted: make(chan struct{}, 1),
	}
	provisioner := &convergenceWorkerProvisioner{reconciled: make(chan struct{}, 1)}
	worker := newEnvironmentConvergenceWorker(t, repo, newConvergenceIsolatedReconciler(t, repo, provisioner))
	worker.Start(context.Background())
	waitForWorker(t, repo.recoveryStarted)
	waitForWorker(t, repo.convergenceStarted)

	worker.RequestEnvironmentConverge(environmentID)
	waitForWorker(t, provisioner.reconciled)
	stopEnvironmentConvergenceWorker(t, worker)
}

func TestEnvironmentConvergenceWorker_CoalescesRepeatedRequestsForOneEnvironment(t *testing.T) {
	provisioner := &convergenceWorkerProvisioner{}
	worker, environments := newEnvironmentSweepWorker(t, provisioner)
	id := seedConvergenceEnvironment(t, environments,
		appdeploy.EnvironmentStatusReady, appdeploy.EnvironmentModeIsolated)

	for range 10 {
		worker.RequestEnvironmentConverge(id)
	}
	worker.convergePending(t.Context())

	if got := provisioner.runnerCallCount(); got != 1 {
		t.Fatalf("ReconcileRunners calls = %d, want 1", got)
	}
}

func TestEnvironmentConvergenceWorker_ConvergesEveryRequestedEnvironment(t *testing.T) {
	provisioner := &convergenceWorkerProvisioner{}
	worker, environments := newEnvironmentSweepWorker(t, provisioner)
	for range 3 {
		worker.RequestEnvironmentConverge(seedConvergenceEnvironment(t, environments,
			appdeploy.EnvironmentStatusReady, appdeploy.EnvironmentModeIsolated))
	}

	worker.convergePending(t.Context())

	if got := provisioner.runnerCallCount(); got != 3 {
		t.Fatalf("ReconcileRunners calls = %d, want 3", got)
	}
}

func TestEnvironmentConvergenceWorker_RequestDuringConvergeRunsAnotherRound(t *testing.T) {
	environmentID := uuid.New()
	repo := &convergenceWorkerEnvironmentRepo{
		environment: &biz.Environment{
			ID:      environmentID,
			Mode:    appdeploy.EnvironmentModeIsolated,
			Backend: appdeploy.EnvironmentBackendKubernetes,
			Status:  appdeploy.EnvironmentStatusReady,
		},
		recoveryStarted:    make(chan struct{}, 1),
		convergenceStarted: make(chan struct{}, 1),
	}
	release := make(chan struct{})
	provisioner := &convergenceWorkerProvisioner{
		reconciled:   make(chan struct{}, 1),
		blockRunners: release,
	}
	worker := newEnvironmentConvergenceWorker(t, repo, newConvergenceIsolatedReconciler(t, repo, provisioner))
	worker.Start(context.Background())
	waitForWorker(t, repo.recoveryStarted)
	waitForWorker(t, repo.convergenceStarted)

	worker.RequestEnvironmentConverge(environmentID)
	waitForWorker(t, provisioner.reconciled)
	worker.RequestEnvironmentConverge(environmentID)
	close(release)
	waitForWorker(t, provisioner.reconciled)
	stopEnvironmentConvergenceWorker(t, worker)

	if got := provisioner.runnerCallCount(); got != 2 {
		t.Fatalf("ReconcileRunners calls = %d, want 2", got)
	}
}

func TestEnvironmentConvergenceWorker_RecoversFromPanic(t *testing.T) {
	repo := &convergenceWorkerEnvironmentRepo{panicOnRecovery: true}
	worker := newEnvironmentConvergenceWorker(t, repo, nil)

	worker.recoverUnfinished(context.Background())
	repo.setRecoveryPanic(false)
	worker.recoverUnfinished(context.Background())

	if got, want := repo.recoveryCallCount(), 2; got != want {
		t.Fatalf("recovery calls = %d, want %d", got, want)
	}
}

// A deploy pokes its own environment, so an isolated environment mid-deploy is
// already covered. The sweep exists for the opposite case: one that nobody is
// deploying to, whose cluster state has drifted with nothing left to notice.
// Scoping this sweep to environments with a candidate revision would leave exactly
// those environments unconverged forever.
func TestEnvironmentConvergenceWorker_ConvergesIsolatedEnvironmentWithoutCandidateRevision(t *testing.T) {
	provisioner := &convergenceWorkerProvisioner{}
	worker, environments := newEnvironmentSweepWorker(t, provisioner)
	id := seedConvergenceEnvironment(t, environments,
		appdeploy.EnvironmentStatusReady, appdeploy.EnvironmentModeIsolated)

	require.NoError(t, worker.convergeReadyEnvironments(t.Context()))

	if provisioner.runnerCallCount() != 1 {
		t.Fatalf("ReconcileRunners calls = %d, want 1 for environment %s", provisioner.runnerCallCount(), id)
	}
}

// A shared environment's runner is re-applied too. Nothing else does it once the
// request that created the environment is over, so a runner image that changed
// in configuration would otherwise never reach a serving shared environment —
// which is exactly what happened when this sweep covered only isolated ones.
func TestEnvironmentConvergenceWorker_ConvergesSharedEnvironmentRunner(t *testing.T) {
	provisioner := &convergenceWorkerProvisioner{}
	worker, environments := newEnvironmentSweepWorker(t, provisioner)
	seedConvergenceEnvironment(t, environments,
		appdeploy.EnvironmentStatusReady, appdeploy.EnvironmentModeShared)

	require.NoError(t, worker.convergeReadyEnvironments(t.Context()))

	if provisioner.callCount() != 1 {
		t.Fatalf("ReconcileEnvironment calls = %d, want 1 for the shared runner", provisioner.callCount())
	}
}

// A non-ready environment has no desired runner set yet, so sweeping it would
// re-apply a spec nothing asked for.
func TestEnvironmentConvergenceWorker_ConvergeSkipsNotReady(t *testing.T) {
	provisioner := &convergenceWorkerProvisioner{}
	worker, environments := newEnvironmentSweepWorker(t, provisioner)
	seedConvergenceEnvironment(t, environments,
		appdeploy.EnvironmentStatusPending, appdeploy.EnvironmentModeIsolated)

	require.NoError(t, worker.convergeReadyEnvironments(t.Context()))

	if provisioner.runnerCallCount() != 0 || provisioner.callCount() != 0 {
		t.Fatalf("calls = %d reconcile / %d environment, want 0/0",
			provisioner.runnerCallCount(), provisioner.callCount())
	}
}

// One environment's provisioner failure must not strand the environments queued
// behind it; the sweep logs and carries on.
func TestEnvironmentConvergenceWorker_ConvergeContinuesPastOneFailure(t *testing.T) {
	provisioner := &convergenceWorkerProvisioner{err: errors.New("boom")}
	worker, environments := newEnvironmentSweepWorker(t, provisioner)
	for range 3 {
		seedConvergenceEnvironment(t, environments,
			appdeploy.EnvironmentStatusReady, appdeploy.EnvironmentModeIsolated)
	}

	require.NoError(t, worker.convergeReadyEnvironments(t.Context()))

	if provisioner.runnerCallCount() != 3 {
		t.Fatalf("ReconcileRunners calls = %d, want 3", provisioner.runnerCallCount())
	}
}

// A provisioner that never returns is worse than one that fails: without a
// per-environment deadline it holds the single convergence goroutine forever and
// every environment behind it stays unconverged.
func TestEnvironmentConvergenceWorker_ConvergeTimesOutOneEnvironment(t *testing.T) {
	provisioner := &convergenceWorkerProvisioner{hangCalls: 1}
	worker, environments := newEnvironmentSweepWorker(t, provisioner)
	worker.perEnvironmentTimeout = 50 * time.Millisecond
	for range 2 {
		seedConvergenceEnvironment(t, environments,
			appdeploy.EnvironmentStatusReady, appdeploy.EnvironmentModeShared)
	}

	require.NoError(t, worker.convergeReadyEnvironments(t.Context()))

	if provisioner.callCount() != 2 {
		t.Fatalf("ReconcileEnvironment calls = %d, want 2", provisioner.callCount())
	}
}

func TestEnvironmentConvergenceWorker_RecoveryContinuesPastOneFailure(t *testing.T) {
	provisioner := &convergenceWorkerProvisioner{err: errors.New("boom")}
	worker, environments := newEnvironmentSweepWorker(t, provisioner)
	for range 3 {
		seedConvergenceEnvironment(t, environments,
			appdeploy.EnvironmentStatusPending, appdeploy.EnvironmentModeShared)
	}

	require.NoError(t, worker.recoverUnfinishedEnvironments(t.Context()))

	if provisioner.callCount() != 3 {
		t.Fatalf("ReconcileEnvironment calls = %d, want 3", provisioner.callCount())
	}
}
