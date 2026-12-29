package worker

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
)

type reaperWorkerRepo struct {
	biz.DeploymentRepo

	called atomic.Int32
	scanFn func(context.Context, biz.DeploymentRecoveryScan) ([]biz.DeploymentRecoveryTarget, error)
}

func (r *reaperWorkerRepo) ListRecoveryTargets(
	ctx context.Context,
	scan biz.DeploymentRecoveryScan,
) ([]biz.DeploymentRecoveryTarget, error) {
	r.called.Add(1)
	if r.scanFn != nil {
		return r.scanFn(ctx, scan)
	}
	return r.DeploymentRepo.ListRecoveryTargets(ctx, scan)
}

func newReaperWorker(t *testing.T, repo *reaperWorkerRepo, leases *workerLeaseProvider) *DeploymentReaperWorker {
	t.Helper()
	testRepos := mustNewWorkerTestRepos()
	t.Cleanup(func() {
		if err := testRepos.close(); err != nil {
			t.Errorf("close worker test database: %v", err)
		}
	})
	repo.DeploymentRepo = testRepos.deployments
	logger := slog.New(slog.DiscardHandler)
	operations := appdeploydata.NewDeploymentOperationRepo(testRepos.enterprise)
	lifecycle := biz.NewDeploymentLifecycle(biz.DeploymentLifecycleParams{
		Deployments: repo,
		Revisions:   testRepos.revisions,
		Operations:  operations,
		Runners:     testRepos.runners,
		Logger:      logger,
	})
	recovery := biz.NewDeploymentRecovery(repo, operations, testRepos.environments, lifecycle, nil, logger)
	w, err := NewDeploymentReaperWorker(
		recovery,
		biz.NewRetirementReaper(testRepos.retirements, testRepos.deployments, testRepos.environments, nil, logger),
		leases,
		logger,
	)
	if err != nil {
		t.Fatalf("NewDeploymentReaperWorker: %v", err)
	}
	return w
}

func TestDeploymentReaperWorker_ContentionSkipsReaper(t *testing.T) {
	repo := &reaperWorkerRepo{}
	lease := &workerLease{}
	w := newReaperWorker(t, repo, &workerLeaseProvider{lease: lease, acquired: false})

	w.runTick(context.Background())

	if got := repo.called.Load(); got != 0 {
		t.Fatalf("reaper calls = %d, want 0", got)
	}
	if got := lease.releases.Load(); got != 0 {
		t.Fatalf("lease releases = %d, want 0", got)
	}
}

func TestDeploymentReaperWorker_ReleasesLeaseWithNonCancelledContext(t *testing.T) {
	repo := &reaperWorkerRepo{}
	lease := &workerLease{}
	w := newReaperWorker(t, repo, &workerLeaseProvider{lease: lease, acquired: true})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	w.runTick(ctx)

	if got := lease.releases.Load(); got != 1 {
		t.Fatalf("lease releases = %d, want 1", got)
	}
	if lease.releaseCtxCancelled.Load() {
		t.Fatal("lease release inherited worker cancellation")
	}
}

func TestDeploymentReaperWorker_StopCancelsAndDrainsTick(t *testing.T) {
	entered := make(chan struct{})
	repo := &reaperWorkerRepo{scanFn: func(ctx context.Context, _ biz.DeploymentRecoveryScan) ([]biz.DeploymentRecoveryTarget, error) {
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	lease := &workerLease{}
	w := newReaperWorker(t, repo, &workerLeaseProvider{lease: lease, acquired: true})
	w.interval = time.Millisecond

	w.Start(context.Background())
	<-entered
	w.requestStop()
	if err := w.wait(context.Background()); err != nil {
		t.Fatalf("wait: %v", err)
	}

	if got := lease.releases.Load(); got != 1 {
		t.Fatalf("lease releases = %d, want 1", got)
	}
	if lease.releaseCtxCancelled.Load() {
		t.Fatal("lease release inherited worker cancellation")
	}
}

func TestDeploymentReaperWorker_ParentCancellationStopsWork(t *testing.T) {
	entered := make(chan struct{})
	cancelled := make(chan struct{})
	repo := &reaperWorkerRepo{scanFn: func(ctx context.Context, _ biz.DeploymentRecoveryScan) ([]biz.DeploymentRecoveryTarget, error) {
		close(entered)
		<-ctx.Done()
		close(cancelled)
		return nil, ctx.Err()
	}}
	w := newReaperWorker(t, repo, &workerLeaseProvider{lease: &workerLease{}, acquired: true})
	w.interval = time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	w.Start(ctx)
	defer func() {
		w.requestStop()
		if err := w.wait(context.Background()); err != nil {
			t.Errorf("wait: %v", err)
		}
	}()

	<-entered
	cancel()
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("reaper did not observe parent cancellation")
	}
}

func TestDeploymentReaperWorker_LeaseLossCancelsOperation(t *testing.T) {
	operationCancelled := make(chan struct{})
	repo := &reaperWorkerRepo{scanFn: func(ctx context.Context, _ biz.DeploymentRecoveryScan) ([]biz.DeploymentRecoveryTarget, error) {
		<-ctx.Done()
		close(operationCancelled)
		return nil, ctx.Err()
	}}
	lease := &workerLease{extendErr: errors.New("lease lost")}
	w := newReaperWorker(t, repo, &workerLeaseProvider{lease: lease, acquired: true})
	w.timeout = time.Second
	w.heartbeat = time.Millisecond

	w.runTick(context.Background())

	<-operationCancelled
	if got := lease.extends.Load(); got == 0 {
		t.Fatal("lease was not extended")
	}
	if got := lease.releases.Load(); got != 1 {
		t.Fatalf("lease releases = %d, want 1", got)
	}
}

func TestDeploymentReaperWorker_PanicStopsHeartbeatBeforeRelease(t *testing.T) {
	repo := &reaperWorkerRepo{scanFn: func(context.Context, biz.DeploymentRecoveryScan) ([]biz.DeploymentRecoveryTarget, error) {
		panic("reaper panic")
	}}
	lease := &workerLease{}
	w := newReaperWorker(t, repo, &workerLeaseProvider{lease: lease, acquired: true})
	w.heartbeat = time.Millisecond

	w.runTick(context.Background())
	first := lease.extends.Load()
	time.Sleep(5 * time.Millisecond)

	if got := lease.extends.Load(); got != first {
		t.Fatalf("lease extensions continued after panic: before=%d after=%d", first, got)
	}
	if got := lease.releases.Load(); got != 1 {
		t.Fatalf("lease releases = %d, want 1", got)
	}
}

func TestDeploymentReaperWorker_LogsInconsistentDeployments(t *testing.T) {
	repo := &reaperWorkerRepo{}
	w := newReaperWorker(t, repo, &workerLeaseProvider{lease: &workerLease{}, acquired: true})
	var logs bytes.Buffer
	w.logger = slog.New(slog.NewTextHandler(&logs, nil))
	w.recoverDeployments = func(context.Context, time.Time, time.Duration, int) (biz.DeploymentRecoveryResult, error) {
		return biz.DeploymentRecoveryResult{Scanned: 3, Inconsistent: 3}, nil
	}

	w.runTick(context.Background())

	if !strings.Contains(logs.String(), "inconsistent=3") {
		t.Fatalf("reaper log = %q, want inconsistent deployment count", logs.String())
	}
}
