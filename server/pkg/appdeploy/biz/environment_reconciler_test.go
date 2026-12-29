package biz_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

type environmentProvisioner struct {
	mu             sync.Mutex
	validateCalls  int
	reconcileCalls int
	runnerCalls    int
	err            error
	fn             func(context.Context, biz.EnvironmentSpec) error
}

type recordingProvisionFailureRecorder struct {
	mu       sync.Mutex
	failures []biz.RunnerProvisionFailure
}

func (r *recordingProvisionFailureRecorder) RecordRunnerProvisionFailure(
	_ context.Context,
	failure biz.RunnerProvisionFailure,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failures = append(r.failures, failure)
	return nil
}

func (r *recordingProvisionFailureRecorder) recordedFailures() []biz.RunnerProvisionFailure {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.failures)
}

func (*environmentProvisioner) Backend() appdeploy.EnvironmentBackend {
	return appdeploy.EnvironmentBackendKubernetes
}

func (f *environmentProvisioner) CheckEnvironmentAccess(context.Context, biz.EnvironmentSpec) error {
	f.mu.Lock()
	f.validateCalls++
	f.mu.Unlock()
	return nil
}

func (f *environmentProvisioner) ReconcileEnvironment(ctx context.Context, spec biz.EnvironmentSpec) error {
	f.mu.Lock()
	f.reconcileCalls++
	fn := f.fn
	err := f.err
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, spec)
	}
	return err
}

func (f *environmentProvisioner) ReconcileRunners(ctx context.Context, spec biz.EnvironmentSpec) error {
	f.mu.Lock()
	f.runnerCalls++
	fn := f.fn
	err := f.err
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, spec)
	}
	return err
}

func (*environmentProvisioner) TeardownEnvironment(context.Context, biz.EnvironmentSpec) error {
	return nil
}

func (*environmentProvisioner) TestConnection(context.Context, biz.EnvironmentSpec) (biz.ConnectionResult, error) {
	return biz.ConnectionResult{OK: true}, nil
}

func (f *environmentProvisioner) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reconcileCalls
}

func (f *environmentProvisioner) validationCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.validateCalls
}

func (f *environmentProvisioner) runnerCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.runnerCalls
}

func (f *environmentProvisioner) provisioners() biz.EnvironmentProvisioners {
	return biz.EnvironmentProvisioners{f.Backend(): f}
}

func seedEnvironment(t *testing.T, repo biz.EnvironmentRepo, status appdeploy.EnvironmentStatus) uuid.UUID {
	t.Helper()
	return seedEnvironmentMode(t, repo, status, appdeploy.EnvironmentModeShared)
}

// Isolated environments run no environment-level runner, so bootstrap settles
// their readiness on its own — the only case where it still writes ready.
func seedEnvironmentMode(
	t *testing.T,
	repo biz.EnvironmentRepo,
	status appdeploy.EnvironmentStatus,
	mode appdeploy.EnvironmentMode,
) uuid.UUID {
	t.Helper()
	return seedEnvironmentPool(t, repo, status, mode, 0)
}

func seedEnvironmentPool(
	t *testing.T,
	repo biz.EnvironmentRepo,
	status appdeploy.EnvironmentStatus,
	mode appdeploy.EnvironmentMode,
	pool float64,
) uuid.UUID {
	t.Helper()
	id := uuid.New()
	env := newTestEnvironment(id, "env-"+id.String(), status)
	env.Mode = mode
	if pool > 0 {
		env.CPUPool = mustMilliCPU(pool)
	}
	createEnvironmentInTx(t, repo, env, seedCPUQuota)
	return id
}

func requireNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func newEnvironmentReconciler(t *testing.T, repo biz.EnvironmentRepo, runners biz.RunnerRepo, provisioners biz.EnvironmentProvisioners) *biz.EnvironmentReconciler {
	t.Helper()
	return biz.NewEnvironmentReconciler(repo, runners, provisioners, discardLogger())
}

// Applying a shared environment's spec only proves Kubernetes accepted it. The
// environment stays pending until its runner dials in and applies an
// assignment, which is what proveEnvironmentReady acts on.
func TestEnvironmentReconciler_LeavesSharedEnvironmentPending(t *testing.T) {
	db := newEnvironmentTestDB(t)
	id := seedEnvironment(t, db.environments, appdeploy.EnvironmentStatusPending)
	executor := &environmentProvisioner{}
	uc := newEnvironmentReconciler(t, db.environments, db.runners, executor.provisioners())

	requireNoError(t, uc.Reconcile(t.Context(), id))

	got, err := db.environments.Get(t.Context(), id)
	requireNoError(t, err)
	if got.Status != appdeploy.EnvironmentStatusPending {
		t.Fatalf("status = %s, want pending", got.Status)
	}
	if executor.callCount() != 1 {
		t.Fatalf("executor calls = %d, want 1", executor.callCount())
	}
	if executor.validationCount() != 1 {
		t.Fatalf("validation calls = %d, want 1", executor.validationCount())
	}
}

func TestEnvironmentReconciler_ReadiesIsolatedEnvironment(t *testing.T) {
	db := newEnvironmentTestDB(t)
	id := seedEnvironmentMode(t, db.environments, appdeploy.EnvironmentStatusPending, appdeploy.EnvironmentModeIsolated)
	executor := &environmentProvisioner{}
	uc := newEnvironmentReconciler(t, db.environments, db.runners, executor.provisioners())

	requireNoError(t, uc.Reconcile(t.Context(), id))

	got, err := db.environments.Get(t.Context(), id)
	requireNoError(t, err)
	if got.Status != appdeploy.EnvironmentStatusReady {
		t.Fatalf("status = %s, want ready", got.Status)
	}
}

func TestEnvironmentReconciler_DoesNotReviveDeletingEnvironment(t *testing.T) {
	db := newEnvironmentTestDB(t)
	id := seedEnvironment(t, db.environments, appdeploy.EnvironmentStatusDeleting)
	executor := &environmentProvisioner{}
	uc := newEnvironmentReconciler(t, db.environments, db.runners, executor.provisioners())

	requireNoError(t, uc.Reconcile(t.Context(), id))

	got, err := db.environments.Get(t.Context(), id)
	requireNoError(t, err)
	if got.Status != appdeploy.EnvironmentStatusDeleting {
		t.Fatalf("status = %s, want deleting", got.Status)
	}
	if executor.callCount() != 0 {
		t.Fatalf("executor calls = %d, want 0", executor.callCount())
	}
}

func TestEnvironmentReconciler_ExternalRemainsPendingUntilRunnerBootstrap(t *testing.T) {
	db := newEnvironmentTestDB(t)
	env := newExternalTestEnvironment(uuid.New(), "external", appdeploy.EnvironmentStatusPending)
	createEnvironmentInTx(t, db.environments, env, seedCPUQuota)
	executor := &environmentProvisioner{}
	uc := newEnvironmentReconciler(t, db.environments, db.runners, executor.provisioners())

	requireNoError(t, uc.Reconcile(t.Context(), env.ID))

	got, err := db.environments.Get(t.Context(), env.ID)
	requireNoError(t, err)
	if got.Status != appdeploy.EnvironmentStatusPending {
		t.Fatalf("status = %s, want admission", got.Status)
	}
	if executor.callCount() != 0 {
		t.Fatalf("executor calls = %d, want 0", executor.callCount())
	}
}

func TestEnvironmentReconciler_TerminalErrorsTransitionToFailed(t *testing.T) {
	tests := []struct {
		name string
		code biz.BootstrapErrorCode
	}{
		{name: "insufficient rbac", code: biz.BootstrapErrInsufficientRBAC},
		{name: "authentication rejected", code: biz.BootstrapErrAuthRejected},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := newEnvironmentTestDB(t)
			id := seedEnvironment(t, db.environments, appdeploy.EnvironmentStatusPending)
			executor := &environmentProvisioner{err: &biz.BootstrapError{Code: tt.code, Message: tt.name}}
			uc := newEnvironmentReconciler(t, db.environments, db.runners, executor.provisioners())

			requireNoError(t, uc.Reconcile(t.Context(), id))

			got, err := db.environments.Get(t.Context(), id)
			requireNoError(t, err)
			if got.Status != appdeploy.EnvironmentStatusFailed {
				t.Fatalf("status = %s, want failed", got.Status)
			}
			if got.LastError == nil || got.LastError.Code != string(tt.code) {
				t.Fatalf("last error = %+v, want code %s", got.LastError, tt.code)
			}
			if executor.callCount() != 1 {
				t.Fatalf("executor calls = %d, want 1", executor.callCount())
			}
		})
	}
}

func TestEnvironmentReconciler_TransientErrorsRemainPending(t *testing.T) {
	tests := []struct {
		name string
		code biz.BootstrapErrorCode
	}{
		{name: "k8s unreachable", code: biz.BootstrapErrK8sUnreachable},
		{name: "apply failed", code: biz.BootstrapErrApplyFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := newEnvironmentTestDB(t)
			id := seedEnvironment(t, db.environments, appdeploy.EnvironmentStatusPending)
			executor := &environmentProvisioner{fn: func(context.Context, biz.EnvironmentSpec) error {
				return &biz.BootstrapError{Code: tt.code, Message: tt.name}
			}}
			uc := newEnvironmentReconciler(t, db.environments, db.runners, executor.provisioners())

			if err := uc.Reconcile(t.Context(), id); err == nil {
				t.Fatal("Bootstrap error = nil, want transient error")
			}

			got, err := db.environments.Get(t.Context(), id)
			requireNoError(t, err)
			if got.Status != appdeploy.EnvironmentStatusPending {
				t.Fatalf("status = %s, want pending", got.Status)
			}
			unfinished, err := db.environments.ListUnfinished(t.Context())
			requireNoError(t, err)
			if !slices.ContainsFunc(unfinished, func(env *biz.Environment) bool { return env.ID == id }) {
				t.Fatalf("environment %s dropped out of unfinished recovery", id)
			}
		})
	}
}

// A ready environment converges: its spec is re-applied so a rename or a CPU
// change reaches the cluster. It is not re-validated — the cluster already
// proved it accepts us when the environment first went ready.
func TestEnvironmentReconciler_ReadyEnvironmentConvergesWithoutRevalidating(t *testing.T) {
	db := newEnvironmentTestDB(t)
	id := seedEnvironment(t, db.environments, appdeploy.EnvironmentStatusReady)
	executor := &environmentProvisioner{}
	uc := newEnvironmentReconciler(t, db.environments, db.runners, executor.provisioners())

	requireNoError(t, uc.Reconcile(t.Context(), id))

	if executor.callCount() != 1 {
		t.Fatalf("reconcile calls = %d, want 1", executor.callCount())
	}
	if executor.validationCount() != 0 {
		t.Fatalf("validation calls = %d, want 0", executor.validationCount())
	}
	got, err := db.environments.Get(t.Context(), id)
	requireNoError(t, err)
	if got.Status != appdeploy.EnvironmentStatusReady {
		t.Fatalf("status = %s, want ready", got.Status)
	}
}

// Unfinished recovery is driven by status: only environments that still owe work are in
// it, so a ready environment must not keep the loop busy.
func TestEnvironmentRepo_ListUnfinishedHoldsOnlyOutstandingWork(t *testing.T) {
	db := newEnvironmentTestDB(t)
	candidateID := seedEnvironment(t, db.environments, appdeploy.EnvironmentStatusPending)
	deletingID := seedEnvironment(t, db.environments, appdeploy.EnvironmentStatusDeleting)
	seedEnvironment(t, db.environments, appdeploy.EnvironmentStatusReady)
	seedEnvironment(t, db.environments, appdeploy.EnvironmentStatusFailed)

	unfinished, err := db.environments.ListUnfinished(t.Context())
	requireNoError(t, err)

	got := make([]uuid.UUID, 0, len(unfinished))
	for _, env := range unfinished {
		got = append(got, env.ID)
	}
	if len(got) != 2 || !slices.Contains(got, candidateID) || !slices.Contains(got, deletingID) {
		t.Fatalf("unfinished = %v, want pending %s and deleting %s only", got, candidateID, deletingID)
	}
}

func TestIsolatedRunnerReconciler_RecordsProvisionFailure(t *testing.T) {
	tests := []struct {
		name         string
		kind         biz.IsolatedProvisionFailureKind
		deploymentID uuid.UUID
		targeted     bool
		wantFailures int
	}{
		{
			name:         "environment wide transient failure",
			kind:         biz.IsolatedProvisionFailureTargetUnavailable,
			wantFailures: 0,
		},
		{
			name:         "targeted terminal failure",
			kind:         biz.IsolatedProvisionFailureTargetAccessDenied,
			deploymentID: uuid.New(),
			targeted:     true,
			wantFailures: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := newEnvironmentTestDB(t)
			environmentID := uuid.New()
			env := newTestEnvironment(environmentID, "environment", appdeploy.EnvironmentStatusReady)
			env.Mode = appdeploy.EnvironmentModeIsolated
			db.createEnvironment(t, env)

			cause := errors.New(tt.name)
			provisionErr := cause
			if tt.targeted {
				provisionErr = &biz.IsolatedProvisionError{DeploymentID: tt.deploymentID, Kind: tt.kind, Cause: cause}
			}
			executor := &environmentProvisioner{err: provisionErr}
			recorder := &recordingProvisionFailureRecorder{}
			uc := biz.NewIsolatedRunnerReconciler(
				db.environments,
				biz.IsolatedRunnerProvisioners{executor.Backend(): executor},
				recorder,
				discardLogger(),
			)

			err := uc.Reconcile(t.Context(), environmentID)
			if !errors.Is(err, cause) {
				t.Fatalf("Reconcile err = %v, want provision error", err)
			}
			if executor.runnerCallCount() != 1 || executor.callCount() != 0 {
				t.Fatalf("runner calls = %d, environment calls = %d, want 1 and 0", executor.runnerCallCount(), executor.callCount())
			}
			failures := recorder.recordedFailures()
			if len(failures) != tt.wantFailures {
				t.Fatalf("recorded failures = %+v, want %d", failures, tt.wantFailures)
			}
			if tt.wantFailures == 0 {
				return
			}
			failure := failures[0]
			if failure.EnvironmentID != environmentID || failure.DeploymentID != tt.deploymentID ||
				failure.Kind != tt.kind {
				t.Fatalf("recorded failure = %+v", failure)
			}
		})
	}
}

type casContextRecordingRepo struct {
	biz.EnvironmentRepo
	mu         sync.Mutex
	casCtxErrs []error
}

func (r *casContextRecordingRepo) CASStatus(
	ctx context.Context,
	id uuid.UUID,
	expectedVersion int,
	status appdeploy.EnvironmentStatus,
	statusMessage string,
	lastError *biz.EnvironmentError,
) error {
	r.mu.Lock()
	r.casCtxErrs = append(r.casCtxErrs, ctx.Err())
	r.mu.Unlock()
	return r.EnvironmentRepo.CASStatus(ctx, id, expectedVersion, status, statusMessage, lastError)
}

func (r *casContextRecordingRepo) lastCASContextError() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.casCtxErrs) == 0 {
		return nil
	}
	return r.casCtxErrs[len(r.casCtxErrs)-1]
}

// Provisioning now runs inside the caller's request, so the caller can vanish
// mid-flight. Once the cluster has accepted the spec that is a fact, and the
// status write is detached from the caller so the database cannot end up
// disagreeing with the cluster about it.
func TestEnvironmentReconciler_RecordsOutcomeAfterCallerCancels(t *testing.T) {
	db := newEnvironmentTestDB(t)
	id := seedEnvironmentMode(t, db.environments, appdeploy.EnvironmentStatusPending, appdeploy.EnvironmentModeIsolated)
	repo := &casContextRecordingRepo{EnvironmentRepo: db.environments}
	ctx, cancel := context.WithCancel(t.Context())
	executor := &environmentProvisioner{fn: func(context.Context, biz.EnvironmentSpec) error {
		cancel()
		return nil
	}}
	uc := newEnvironmentReconciler(t, repo, db.runners, executor.provisioners())

	requireNoError(t, uc.Reconcile(ctx, id))
	got, err := db.environments.Get(t.Context(), id)
	requireNoError(t, err)
	if got.Status != appdeploy.EnvironmentStatusReady {
		t.Fatalf("status = %s, want ready", got.Status)
	}
	if err := repo.lastCASContextError(); err != nil {
		t.Fatalf("status write inherited the cancelled context: %v", err)
	}
}

func TestEnvironmentReconciler_RecordsTerminalFailureAfterCallerCancels(t *testing.T) {
	db := newEnvironmentTestDB(t)
	id := seedEnvironment(t, db.environments, appdeploy.EnvironmentStatusPending)
	repo := &casContextRecordingRepo{EnvironmentRepo: db.environments}
	ctx, cancel := context.WithCancel(t.Context())
	executor := &environmentProvisioner{fn: func(context.Context, biz.EnvironmentSpec) error {
		cancel()
		return &biz.BootstrapError{Code: biz.BootstrapErrInsufficientRBAC, Message: "missing rbac"}
	}}
	uc := newEnvironmentReconciler(t, repo, db.runners, executor.provisioners())

	requireNoError(t, uc.Reconcile(ctx, id))
	got, err := db.environments.Get(t.Context(), id)
	requireNoError(t, err)
	if got.Status != appdeploy.EnvironmentStatusFailed {
		t.Fatalf("status = %s, want failed", got.Status)
	}
	if err := repo.lastCASContextError(); err != nil {
		t.Fatalf("status write inherited the cancelled context: %v", err)
	}
}

func TestIsolatedRunnerReconciler_RecordsEveryJoinedProvisionFailure(t *testing.T) {
	db := newEnvironmentTestDB(t)
	environmentID := uuid.New()
	env := newTestEnvironment(environmentID, "environment", appdeploy.EnvironmentStatusReady)
	env.Mode = appdeploy.EnvironmentModeIsolated
	db.createEnvironment(t, env)

	first := &biz.IsolatedProvisionError{
		DeploymentID: uuid.New(),
		Kind:         biz.IsolatedProvisionFailureTargetInvalid,
		Cause:        errors.New("first"),
	}
	untargeted := &biz.IsolatedProvisionError{
		Kind:  biz.IsolatedProvisionFailureTargetUnavailable,
		Cause: errors.New("environment wide"),
	}
	second := &biz.IsolatedProvisionError{
		DeploymentID: uuid.New(),
		Kind:         biz.IsolatedProvisionFailureInternal,
		Cause:        errors.New("second"),
	}
	executor := &environmentProvisioner{err: errors.Join(first, untargeted, second)}
	recorder := &recordingProvisionFailureRecorder{}
	uc := biz.NewIsolatedRunnerReconciler(
		db.environments,
		biz.IsolatedRunnerProvisioners{executor.Backend(): executor},
		recorder,
		discardLogger(),
	)

	err := uc.Reconcile(t.Context(), environmentID)
	if !errors.Is(err, first) || !errors.Is(err, second) {
		t.Fatalf("Reconcile err = %v, want both provision errors", err)
	}
	failures := recorder.recordedFailures()
	if len(failures) != 2 {
		t.Fatalf("recorded failures = %+v, want 2", failures)
	}
	for i, want := range []*biz.IsolatedProvisionError{first, second} {
		if failures[i].EnvironmentID != environmentID || failures[i].DeploymentID != want.DeploymentID ||
			failures[i].Kind != want.Kind {
			t.Fatalf("recorded failure[%d] = %+v, want %+v", i, failures[i], want)
		}
	}
}
