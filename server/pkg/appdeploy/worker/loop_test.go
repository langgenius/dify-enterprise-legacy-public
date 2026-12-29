package worker

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// loopHarness parks the loop body until it is released or cancelled, so a test
// can hold the loop mid-flight and inspect what start, stop and wait do to it.
type loopHarness struct {
	*loop
	bodies    atomic.Int32
	cancelled atomic.Bool
	entered   chan struct{}
	release   chan struct{}
}

func newLoopHarness() *loopHarness {
	h := &loopHarness{
		entered: make(chan struct{}, 1),
		release: make(chan struct{}),
	}
	h.loop = newLoop(func(ctx context.Context) {
		h.bodies.Add(1)
		h.entered <- struct{}{}
		select {
		case <-ctx.Done():
			h.cancelled.Store(true)
		case <-h.release:
		}
	})
	return h
}

func TestLoopLifecycle(t *testing.T) {
	tests := map[string]struct {
		act        func(t *testing.T, h *loopHarness)
		wantBodies int32
	}{
		"start runs the body once no matter how often it is called": {
			act: func(t *testing.T, h *loopHarness) {
				h.Start(t.Context())
				h.Start(t.Context())
				<-h.entered
				h.requestStop()
				require.NoError(t, h.wait(t.Context()))
			},
			wantBodies: 1,
		},
		"stop before start drains immediately and refuses a later start": {
			act: func(t *testing.T, h *loopHarness) {
				h.requestStop()
				require.NoError(t, h.wait(t.Context()))
				h.Start(t.Context())
				require.NoError(t, h.wait(t.Context()))
			},
		},
		"stopping twice is safe": {
			act: func(t *testing.T, h *loopHarness) {
				h.Start(t.Context())
				<-h.entered
				h.requestStop()
				require.NoError(t, h.wait(t.Context()))
				h.requestStop()
				require.NoError(t, h.wait(t.Context()))
			},
			wantBodies: 1,
		},
		"stop drains a body that is already in flight": {
			act: func(t *testing.T, h *loopHarness) {
				h.Start(t.Context())
				<-h.entered
				h.requestStop()
				require.NoError(t, h.wait(t.Context()))
				require.True(t, h.cancelled.Load())
			},
			wantBodies: 1,
		},
		"wait gives up on its own deadline while the body runs on": {
			act: func(t *testing.T, h *loopHarness) {
				h.Start(t.Context())
				<-h.entered
				ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
				defer cancel()
				require.ErrorIs(t, h.wait(ctx), context.DeadlineExceeded)
			},
			wantBodies: 1,
		},
		"a drained loop reports success even to an expired context": {
			act: func(t *testing.T, h *loopHarness) {
				h.Start(t.Context())
				<-h.entered
				h.requestStop()
				require.NoError(t, h.wait(t.Context()))
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				require.NoError(t, h.wait(ctx))
			},
			wantBodies: 1,
		},
		"a body that returns on its own drains without a stop": {
			act: func(t *testing.T, h *loopHarness) {
				h.Start(t.Context())
				<-h.entered
				close(h.release)
				require.NoError(t, h.wait(t.Context()))
			},
			wantBodies: 1,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			h := newLoopHarness()
			t.Cleanup(func() {
				h.requestStop()
				require.NoError(t, h.wait(context.Background()))
			})

			test.act(t, h)

			require.Equal(t, test.wantBodies, h.bodies.Load())
		})
	}
}

func TestLoopStopsWhenTheParentContextIsCancelled(t *testing.T) {
	h := newLoopHarness()
	ctx, cancel := context.WithCancel(t.Context())
	h.Start(ctx)
	<-h.entered

	cancel()

	require.NoError(t, h.wait(t.Context()))
	require.True(t, h.cancelled.Load())
}
