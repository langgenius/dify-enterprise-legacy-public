package worker

import (
	"context"
	"fmt"
	"sync"
)

type fakeProcess struct {
	mu sync.Mutex

	pingErr             error
	loadRevisionErrByID map[string]error
	loadRevisionErr     error
	unloadErr           error
	runTaskErr          error
	runTaskResult       Result

	loadRevisionEntered chan struct{}
	loadRevisionRelease chan struct{}

	runTaskEntered chan struct{}
	runTaskRelease chan struct{}

	stopCount     int
	runTaskCalls  int
	loadRevisions []string
	unloadCalls   []string
}

func newFakeProcess() *fakeProcess {
	return &fakeProcess{loadRevisionErrByID: map[string]error{}}
}

func (w *fakeProcess) Ping(context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.pingErr
}

func (w *fakeProcess) LoadRevision(ctx context.Context, rc LoadedRevision) error {
	w.mu.Lock()
	w.loadRevisions = append(w.loadRevisions, rc.RevisionID)
	entered := w.loadRevisionEntered
	release := w.loadRevisionRelease
	var err error
	if e, ok := w.loadRevisionErrByID[rc.RevisionID]; ok {
		err = e
	} else {
		err = w.loadRevisionErr
	}
	if entered != nil {
		select {
		case <-entered:
		default:
			close(entered)
		}
	}
	w.mu.Unlock()

	if release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return err
}

func (w *fakeProcess) UnloadRevision(_ context.Context, revisionID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.unloadCalls = append(w.unloadCalls, revisionID)
	return w.unloadErr
}

func (w *fakeProcess) setUnloadErr(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.unloadErr = err
}

func (w *fakeProcess) RunTask(ctx context.Context, _ LoadedRevision, task RunTask, _ *eventQueue) (Result, error) {
	w.mu.Lock()
	w.runTaskCalls++
	runErr := w.runTaskErr
	res := w.runTaskResult
	entered := w.runTaskEntered
	release := w.runTaskRelease
	if entered != nil {
		select {
		case <-entered:
		default:
			close(entered)
		}
	}
	w.mu.Unlock()

	if release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			return Result{}, ctx.Err()
		}
	}

	if runErr != nil {
		return Result{}, runErr
	}
	if res.WorkflowRunID == "" {
		res.WorkflowRunID = task.WorkflowRunID
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return res, nil
}

func (w *fakeProcess) Stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stopCount++
}

func (w *fakeProcess) stops() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stopCount
}

func (w *fakeProcess) runs() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.runTaskCalls
}

func (w *fakeProcess) residentRevisions() map[string]bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	counts := map[string]int{}
	for _, id := range w.loadRevisions {
		counts[id]++
	}
	for _, id := range w.unloadCalls {
		counts[id]--
	}
	resident := map[string]bool{}
	for id, n := range counts {
		if n > 0 {
			resident[id] = true
		}
	}
	return resident
}

type fakeWorkerFactory struct {
	mu sync.Mutex

	newErrByCall map[int]error
	calls        int
	created      []*fakeProcess

	prep func(int, *fakeProcess)
	// onNew runs outside f.mu so a test may block inside New.
	onNew func(call int)
}

func newFakeWorkerFactory() *fakeWorkerFactory {
	return &fakeWorkerFactory{newErrByCall: map[int]error{}}
}

func (f *fakeWorkerFactory) New(context.Context, int) (*workerProcess, error) {
	f.mu.Lock()
	f.calls++
	call := f.calls
	if err, ok := f.newErrByCall[call]; ok {
		f.mu.Unlock()
		return nil, err
	}
	w := newFakeProcess()
	if f.prep != nil {
		f.prep(call, w)
	}
	f.created = append(f.created, w)
	onNew := f.onNew
	f.mu.Unlock()

	if onNew != nil {
		onNew(call)
	}
	return newWorkerProcess(fmt.Sprintf("fake-process-%d", call), w), nil
}

func (f *fakeWorkerFactory) newCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeWorkerFactory) totalRuns() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	total := 0
	for _, process := range f.created {
		total += process.runs()
	}
	return total
}

func (f *fakeWorkerFactory) worker(i int) *fakeProcess {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.created[i]
}
