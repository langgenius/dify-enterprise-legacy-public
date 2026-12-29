package watcher

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/confmap"
)

const (
	testInterval   = 5 * time.Second
	testMaxBackoff = 60 * time.Second
)

func cfg(tracesEndpoint string) *sysconf.OtelConfig {
	c := &sysconf.OtelConfig{}
	c.TracesEndpoint.Endpoint = tracesEndpoint
	return c
}

// fakeClock records every requested sleep without actually waiting and lets a
// test cancel the context once a given number of sleeps has been requested.
type fakeClock struct {
	sleeps      []time.Duration
	cancelAfter int
	cancel      context.CancelFunc
}

func (f *fakeClock) sleep(ctx context.Context, d time.Duration) bool {
	f.sleeps = append(f.sleeps, d)
	if f.cancel != nil && len(f.sleeps) >= f.cancelAfter {
		f.cancel()
	}
	return ctx.Err() == nil
}

func TestWatch_KeepsPollingAfterFetchErrors(t *testing.T) {
	ctx := context.Background()
	current := cfg("http://old")
	changed := cfg("http://new")

	calls := 0
	fetch := func(context.Context) (*sysconf.OtelConfig, error) {
		calls++
		switch calls {
		case 1, 2, 3:
			return nil, errors.New("db unavailable")
		case 4:
			return current, nil // recovered, unchanged
		default:
			return changed, nil
		}
	}

	clock := &fakeClock{}
	events := 0
	watcherFn := func(ev *confmap.ChangeEvent) {
		events++
		assert.NoError(t, ev.Error)
	}

	err := watch(ctx, current, fetch, watcherFn, testInterval, testMaxBackoff, clock.sleep)
	require.NoError(t, err)

	assert.Equal(t, 5, calls, "should retry through the failures until a change is seen")
	assert.Equal(t, 1, events, "change must be reported exactly once")
	// three error retries with exponential backoff, then one normal poll interval
	assert.Equal(t, []time.Duration{
		5 * time.Second,
		10 * time.Second,
		20 * time.Second,
		5 * time.Second,
	}, clock.sleeps)
}

func TestWatch_BackoffIsCapped(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	fetch := func(context.Context) (*sysconf.OtelConfig, error) {
		return nil, errors.New("still down")
	}
	clock := &fakeClock{cancelAfter: 7, cancel: cancel}

	err := watch(ctx, cfg("http://old"), fetch, func(*confmap.ChangeEvent) {
		t.Fatal("no change should be reported")
	}, testInterval, testMaxBackoff, clock.sleep)
	require.ErrorIs(t, err, context.Canceled)

	assert.Equal(t, []time.Duration{
		5 * time.Second,
		10 * time.Second,
		20 * time.Second,
		40 * time.Second,
		60 * time.Second,
		60 * time.Second,
		60 * time.Second,
	}, clock.sleeps)
}

func TestWatch_UnchangedConfigPollsUntilCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	current := cfg("http://same")
	fetch := func(context.Context) (*sysconf.OtelConfig, error) {
		return cfg("http://same"), nil
	}
	clock := &fakeClock{cancelAfter: 3, cancel: cancel}

	err := watch(ctx, current, fetch, func(*confmap.ChangeEvent) {
		t.Fatal("no change should be reported")
	}, testInterval, testMaxBackoff, clock.sleep)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, []time.Duration{testInterval, testInterval, testInterval}, clock.sleeps)
}

func TestWatch_ReturnsImmediatelyWhenContextAlreadyDone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	fetchCalled := false
	err := watch(ctx, cfg("http://x"), func(context.Context) (*sysconf.OtelConfig, error) {
		fetchCalled = true
		return nil, nil
	}, func(*confmap.ChangeEvent) {}, testInterval, testMaxBackoff, (&fakeClock{}).sleep)

	require.ErrorIs(t, err, context.Canceled)
	assert.False(t, fetchCalled)
}

func TestSleepWithContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.False(t, sleepWithContext(ctx, time.Hour), "cancelled context must not block")

	assert.True(t, sleepWithContext(context.Background(), time.Millisecond))
}
