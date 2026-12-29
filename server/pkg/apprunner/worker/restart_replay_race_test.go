package worker

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func requireWorkerConsistent(t *testing.T, w *worker) {
	t.Helper()

	view := inspectWorker(t, w)
	require.NotNil(t, view.process, "worker must have a serving process")
	fake, ok := view.process.ipc.(*fakeProcess)
	require.True(t, ok, "serving process must be the fake")
	resident := fake.residentRevisions()

	for id := range view.desired {
		require.Contains(t, resident, id,
			"phantom load: the intent set says %s is loaded but the serving process never received it", id)
	}
	for id := range resident {
		require.Contains(t, view.desired, id,
			"lost unload: the process still has %s resident but the intent set dropped it", id)
	}
}

func startBlockedReplay(t *testing.T, revisionID string) (*Pool, *worker, func()) {
	t.Helper()

	replayEntered := make(chan struct{})
	replayRelease := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(replayRelease) }) }
	t.Cleanup(release)

	fw := newFakeWorkerFactory()
	fw.prep = func(call int, process *fakeProcess) {
		if call == 2 {
			process.loadRevisionEntered = replayEntered
			process.loadRevisionRelease = replayRelease
		}
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	t.Cleanup(mgr.Stop)

	loadStubRevision(t, mgr, revisionID)
	worker := mgr.workers[0]
	killWorkerProcess(t, worker, errors.New("broken pipe"))

	select {
	case <-replayEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("restart replay never reached the replacement's IPC load")
	}
	return mgr, worker, release
}

func TestLoadWaitsForReplayToFinish(t *testing.T) {
	mgr, worker, release := startBlockedReplay(t, "ins_x")

	loadDone := make(chan error, 1)
	go func() {
		loadDone <- mgr.LoadRevision(context.Background(), LoadedRevision{
			RevisionID:      "ins_y",
			SourceVersionID: "wf_1",
			DeploymentID:    "rel_1",
			DSLPath:         writeTestDSL(t),
		})
	}()

	select {
	case err := <-loadDone:
		t.Fatalf("load completed during restart replay: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	release()
	select {
	case err := <-loadDone:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("LoadRevision did not return after the replay finished")
	}

	requireWorkerConsistent(t, worker)
}

func TestUnloadWaitsForReplayToFinish(t *testing.T) {
	mgr, worker, release := startBlockedReplay(t, "ins_x")

	unloadDone := make(chan struct{})
	go func() {
		mgr.UnloadRevision("ins_x")
		close(unloadDone)
	}()

	select {
	case <-unloadDone:
		t.Fatal("unload completed during restart replay")
	case <-time.After(50 * time.Millisecond):
	}

	release()
	select {
	case <-unloadDone:
	case <-time.After(5 * time.Second):
		t.Fatal("UnloadRevision did not return after the replay finished")
	}
	require.NotContains(t, inspectWorker(t, worker).desired, "ins_x",
		"UnloadRevision never dropped ins_x from the intent set")

	requireWorkerConsistent(t, worker)
}
