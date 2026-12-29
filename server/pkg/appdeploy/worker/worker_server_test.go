package worker

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

// blockingEnvironmentRepo parks unfinished recovery until it is released, so a
// test can hold one worker mid-flight while it inspects another.
type blockingEnvironmentRepo struct {
	biz.EnvironmentRepo
	entered chan struct{}
	release chan struct{}
}

func (r *blockingEnvironmentRepo) ListUnfinished(context.Context) ([]*biz.Environment, error) {
	close(r.entered)
	<-r.release
	return nil, nil
}

// Stopping must cancel every worker before waiting on any of them. Waiting first
// would serialise the drain: one slow worker would hold up the shutdown of
// workers that could have stopped immediately.
func TestServerStopCancelsAllWorkersBeforeWaiting(t *testing.T) {
	repo := &blockingEnvironmentRepo{entered: make(chan struct{}), release: make(chan struct{})}
	convergence := newEnvironmentConvergenceWorker(t, repo, nil)
	convergence.Start(context.Background())
	<-repo.entered

	reaperEntered := make(chan struct{})
	reaperCancelled := make(chan struct{})
	reaperRepo := &reaperWorkerRepo{scanFn: func(ctx context.Context, _ biz.DeploymentRecoveryScan) ([]biz.DeploymentRecoveryTarget, error) {
		close(reaperEntered)
		<-ctx.Done()
		close(reaperCancelled)
		return nil, ctx.Err()
	}}
	reaper := newReaperWorker(t, reaperRepo, &workerLeaseProvider{lease: &workerLease{}, acquired: true})
	reaper.interval = time.Millisecond
	reaper.Start(context.Background())
	<-reaperEntered

	server := &Server{workers: []*loop{convergence.loop, reaper.loop, newLoop(func(context.Context) {})}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := server.stopWorkers(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stop workers error = %v, want context deadline exceeded", err)
	}
	select {
	case <-reaperCancelled:
	default:
		t.Fatal("reaper was not cancelled while unfinished recovery was still draining")
	}

	close(repo.release)
	if err := server.stopWorkers(context.Background()); err != nil {
		t.Fatalf("drain workers: %v", err)
	}
}
