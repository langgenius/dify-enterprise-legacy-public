package worker

import (
	"context"
	"sync"
)

type poolState uint8

const (
	poolStateNew poolState = iota
	poolStateStarting
	poolStateRunning
	poolStateStopping
	poolStateStopped
)

type poolLifecycle struct {
	mu sync.Mutex

	state    poolState
	startErr error

	ctx    context.Context
	cancel context.CancelFunc

	startDone chan struct{}
	stopDone  chan struct{}
}

func newPoolLifecycle() *poolLifecycle {
	return &poolLifecycle{
		state:     poolStateNew,
		startDone: make(chan struct{}),
		stopDone:  make(chan struct{}),
	}
}

func (l *poolLifecycle) beginStart(ctx context.Context) (context.Context, bool, error) {
	l.mu.Lock()
	switch l.state {
	case poolStateNew:
		l.state = poolStateStarting
		l.ctx, l.cancel = context.WithCancel(ctx)
		poolCtx := l.ctx
		l.mu.Unlock()
		return poolCtx, true, nil
	case poolStateStarting:
		startDone := l.startDone
		l.mu.Unlock()
		return l.waitForStart(ctx, startDone)
	case poolStateRunning:
		poolCtx := l.ctx
		l.mu.Unlock()
		return poolCtx, false, nil
	case poolStateStopping, poolStateStopped:
		err := l.startErr
		if err == nil {
			err = errPoolStopped
		}
		l.mu.Unlock()
		return nil, false, err
	default:
		l.mu.Unlock()
		return nil, false, errPoolStopped
	}
}

func (l *poolLifecycle) waitForStart(ctx context.Context, startDone <-chan struct{}) (context.Context, bool, error) {
	select {
	case <-startDone:
		return l.startResult()
	case <-ctx.Done():
		select {
		case <-startDone:
			return l.startResult()
		default:
			return nil, false, ctx.Err()
		}
	}
}

func (l *poolLifecycle) startResult() (context.Context, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.startErr == nil {
		return l.ctx, false, nil
	}
	return nil, false, l.startErr
}

func (l *poolLifecycle) completeStart(startCtx context.Context, bootErr error) (ownsShutdown bool, err error) {
	l.mu.Lock()
	if l.state == poolStateStarting && bootErr == nil && l.ctx.Err() == nil {
		l.state = poolStateRunning
		close(l.startDone)
		l.mu.Unlock()
		return false, nil
	}

	startErr := bootErr
	if startErr == nil {
		if ctxErr := startCtx.Err(); ctxErr != nil {
			startErr = ctxErr
		} else {
			startErr = errPoolStopped
		}
	}
	l.startErr = startErr
	ownsShutdown = l.state == poolStateStarting
	if ownsShutdown {
		l.state = poolStateStopping
	}
	cancel := l.cancel
	close(l.startDone)
	l.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	return ownsShutdown, startErr
}

func (l *poolLifecycle) requestStop() bool {
	l.mu.Lock()
	ownsShutdown := false
	switch l.state {
	case poolStateNew:
		l.state = poolStateStopping
		l.startErr = errPoolStopped
		close(l.startDone)
		ownsShutdown = true
	case poolStateStarting, poolStateRunning:
		l.state = poolStateStopping
		ownsShutdown = true
	}
	cancel := l.cancel
	l.mu.Unlock()

	if ownsShutdown && cancel != nil {
		cancel()
	}
	return ownsShutdown
}

func (l *poolLifecycle) waitForStartCompletion() {
	<-l.startDone
}

func (l *poolLifecycle) completeStop() {
	l.mu.Lock()
	l.state = poolStateStopped
	close(l.stopDone)
	l.mu.Unlock()
}

func (l *poolLifecycle) startupAbortError(startCtx context.Context) error {
	if err := startCtx.Err(); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.state == poolStateStopping || l.state == poolStateStopped {
		return errPoolStopped
	}
	return nil
}

func (l *poolLifecycle) admit() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch l.state {
	case poolStateRunning:
		if l.ctx.Err() != nil {
			return errPoolStopped
		}
		return nil
	case poolStateStopping, poolStateStopped:
		return errPoolStopped
	default:
		return errPoolNotStarted
	}
}

func (l *poolLifecycle) context() context.Context {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.ctx
}

func (l *poolLifecycle) shuttingDown() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.state == poolStateStopping || l.state == poolStateStopped {
		return true
	}
	return l.ctx != nil && l.ctx.Err() != nil
}

func (l *poolLifecycle) withCancellation(ctx context.Context) (context.Context, context.CancelFunc) {
	poolCtx := l.context()
	opCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(poolCtx, cancel)
	return opCtx, func() {
		stop()
		cancel()
	}
}
