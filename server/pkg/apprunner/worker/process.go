package worker

import "context"

type processIPC interface {
	Ping(ctx context.Context) error
	LoadRevision(ctx context.Context, rc LoadedRevision) error
	UnloadRevision(ctx context.Context, revisionID string) error
	RunTask(ctx context.Context, rc LoadedRevision, task RunTask, events *eventQueue) (Result, error)
	Stop()
}

var _ processIPC = (*pythonProcess)(nil)

// workerProcess names this generation of the process by an opaque handle rather
// than a pid, which can be recycled. Every completion a worker receives carries
// the handle it was issued against.
type workerProcess struct {
	handle string
	ipc    processIPC
	// exited is sent once and never blocks; only the worker still serving with this
	// process reads it.
	exited chan error
}

func newWorkerProcess(handle string, ipc processIPC) *workerProcess {
	return &workerProcess{handle: handle, ipc: ipc, exited: make(chan error, 1)}
}

func (p *workerProcess) reportExit(err error) {
	select {
	case p.exited <- err:
	default:
	}
}

type workerFactory interface {
	New(ctx context.Context, workerID int) (*workerProcess, error)
}
