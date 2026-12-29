package worker

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPoolConcurrentStartsShareBootFailure(t *testing.T) {
	bootErr := errors.New("boot failed")
	factory := newFakeWorkerFactory()
	factory.newErrByCall[1] = bootErr
	mgr := newPoolWithFactory(stubConfig(t, 1), factory)

	const callers = 100
	ready := sync.WaitGroup{}
	ready.Add(callers)
	release := make(chan struct{})
	errs := make(chan error, callers)
	var starts sync.WaitGroup
	starts.Add(callers)
	for range callers {
		go func() {
			defer starts.Done()
			ready.Done()
			<-release
			errs <- mgr.Start(context.Background())
		}()
	}
	ready.Wait()
	close(release)
	starts.Wait()
	close(errs)

	for err := range errs {
		require.ErrorIs(t, err, bootErr)
	}
	require.Equal(t, 1, factory.newCount())
	select {
	case <-mgr.lifecycle.stopDone:
	case <-time.After(time.Second):
		t.Fatal("boot failure did not complete manager shutdown")
	}
}

func TestPoolStartWaiterCancellationDoesNotCancelBootOwner(t *testing.T) {
	workerEntered := make(chan struct{})
	workerRelease := make(chan struct{})
	factory := newFakeWorkerFactory()
	factory.onNew = func(int) {
		close(workerEntered)
		<-workerRelease
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), factory)

	ownerErr := make(chan error, 1)
	go func() {
		ownerErr <- mgr.Start(context.Background())
	}()
	<-workerEntered

	waiterCtx, cancelWaiter := context.WithCancel(context.Background())
	cancelWaiter()
	require.ErrorIs(t, mgr.Start(waiterCtx), context.Canceled)

	close(workerRelease)
	require.NoError(t, <-ownerErr)
	require.NoError(t, mgr.StopContext(context.Background()))
	require.Equal(t, 1, factory.newCount())
}

func TestPoolLifecycleStopWinsBeforeStartSettlement(t *testing.T) {
	lifecycle := newPoolLifecycle()
	startCtx := context.Background()
	_, ownsStartup, err := lifecycle.beginStart(startCtx)
	require.NoError(t, err)
	require.True(t, ownsStartup)
	require.True(t, lifecycle.requestStop())

	ownsShutdown, startErr := lifecycle.completeStart(startCtx, nil)
	require.ErrorIs(t, startErr, errPoolStopped)
	require.False(t, ownsShutdown)
}

func TestPoolLifecycleWaiterKeepsSuccessfulStartResultAfterStop(t *testing.T) {
	lifecycle := newPoolLifecycle()
	startCtx := context.Background()
	_, ownsStartup, err := lifecycle.beginStart(startCtx)
	require.NoError(t, err)
	require.True(t, ownsStartup)

	waiterObservedSettlement := make(chan struct{})
	releaseWaiter := make(chan struct{})
	waiterErr := make(chan error, 1)
	go func() {
		<-lifecycle.startDone
		close(waiterObservedSettlement)
		<-releaseWaiter
		_, _, err := lifecycle.startResult()
		waiterErr <- err
	}()

	ownsShutdown, startErr := lifecycle.completeStart(startCtx, nil)
	require.NoError(t, startErr)
	require.False(t, ownsShutdown)
	<-waiterObservedSettlement
	require.True(t, lifecycle.requestStop())
	close(releaseWaiter)
	require.NoError(t, <-waiterErr)
}

func TestPoolConcurrentStopsFinalizeOnce(t *testing.T) {
	factory := newFakeWorkerFactory()
	mgr := newPoolWithFactory(stubConfig(t, 1), factory)
	require.NoError(t, mgr.Start(context.Background()))

	const callers = 100
	errs := make(chan error, callers)
	var stops sync.WaitGroup
	stops.Add(callers)
	for range callers {
		go func() {
			defer stops.Done()
			errs <- mgr.StopContext(context.Background())
		}()
	}
	stops.Wait()
	close(errs)

	for err := range errs {
		require.NoError(t, err)
	}
	require.Equal(t, 1, factory.worker(0).stops())
}
