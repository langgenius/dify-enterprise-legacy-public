package worker

import (
	"context"
	"sync"
)

// loop is the goroutine lifecycle every appdeploy worker shares: one goroutine
// that runs until its context is cancelled, and a stop that waits for it to
// drain. Each worker supplies the loop body and keeps its own timers, leases and
// channels.
//
// requestStop and wait are split so a server can cancel every worker before
// blocking on any one of them. done is closed exactly once: by the goroutine when
// the body returns, or by requestStop when no goroutine was ever created.
type loop struct {
	run func(context.Context)

	mu      sync.Mutex
	cancel  context.CancelFunc
	started bool
	stopped bool
	done    chan struct{}
}

func newLoop(run func(context.Context)) *loop {
	return &loop{run: run, done: make(chan struct{})}
}

func (l *loop) Start(ctx context.Context) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.started || l.stopped {
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	l.cancel = cancel
	l.started = true
	go func() {
		defer close(l.done)
		defer cancel()
		l.run(runCtx)
	}()
}

func (l *loop) requestStop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped {
		return
	}
	l.stopped = true
	if l.cancel != nil {
		l.cancel()
		return
	}
	// Stopped before start: start will refuse to run from here on, so nothing
	// else will ever close done.
	close(l.done)
}

func (l *loop) wait(ctx context.Context) error {
	// An already-drained loop reports success even when the caller's context is
	// expired. Shutdown did finish, and the select below would otherwise pick
	// between the two ready cases at random.
	select {
	case <-l.done:
		return nil
	default:
	}
	select {
	case <-l.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
