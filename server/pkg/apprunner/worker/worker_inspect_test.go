package worker

import (
	"maps"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// workerView is copied on the loop goroutine itself, so a test can assert on
// loop-owned state without racing its owner.
type workerView struct {
	lifecycle workerLifecycle
	process   *workerProcess
	desired   map[string]LoadedRevision
	loaded    map[string]struct{}
}

type inspectCommand struct {
	reply chan workerView
}

func (c inspectCommand) run(w *worker) {
	c.reply <- workerView{
		lifecycle: w.lifecycle,
		process:   w.process,
		desired:   maps.Clone(w.desiredRevisions),
		loaded:    maps.Clone(w.loadedRevisions),
	}
}

func inspectWorker(t *testing.T, w *worker) workerView {
	t.Helper()
	reply := make(chan workerView, 1)
	select {
	case w.commands <- inspectCommand{reply: reply}:
	case <-time.After(5 * time.Second):
		t.Fatal("worker never accepted an inspect command")
	}
	select {
	case view := <-reply:
		return view
	case <-time.After(5 * time.Second):
		t.Fatal("worker never answered an inspect command")
	}
	return workerView{}
}

func workerProcessOf(t *testing.T, w *worker) *workerProcess {
	t.Helper()
	process := inspectWorker(t, w).process
	require.NotNil(t, process, "worker %d has no process", w.id)
	return process
}

func killWorkerProcess(t *testing.T, w *worker, cause error) *workerProcess {
	t.Helper()
	process := workerProcessOf(t, w)
	process.reportExit(cause)
	return process
}
