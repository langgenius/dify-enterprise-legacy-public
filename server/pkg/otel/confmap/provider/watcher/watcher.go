package watcher

import (
	"context"
	"log/slog"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"go.opentelemetry.io/collector/confmap"
)

const (
	// pollInterval is how often the stored OTel config is re-read while
	// nothing has changed.
	pollInterval = 5 * time.Second
	// maxErrorBackoff caps the delay between retries after consecutive
	// read failures (DB unavailable, decrypt error, ...).
	maxErrorBackoff = 60 * time.Second
)

// fetchFunc reads the current OTel exporter config from the store.
type fetchFunc func(ctx context.Context) (*sysconf.OtelConfig, error)

// sleepFunc waits for d or until ctx is done. It returns false when ctx is done.
type sleepFunc func(ctx context.Context, d time.Duration) bool

// Watch will block until any change is detected, when the resolver
// tries to retrieve again, then another watch will be launched.
//
// Read failures are transient from the watcher's point of view: they are
// logged and retried with exponential backoff instead of ending the watch,
// otherwise a single DB hiccup would silently stop the collector from ever
// picking up dashboard changes until the pod is restarted.
func Watch(ctx context.Context, currentConfig *sysconf.OtelConfig, client *ent.Client, watcher confmap.WatcherFunc) error {
	repo := sysconf.NewSysConfigRepo(client)
	fetch := func(ctx context.Context) (*sysconf.OtelConfig, error) {
		return sysconf.GetOrDefaultOtelExporterEndpoint(ctx, repo)
	}
	err := watch(ctx, currentConfig, fetch, watcher, pollInterval, maxErrorBackoff, sleepWithContext)
	if err == nil {
		// A change was reported to the resolver; it will call Retrieve again
		// with a fresh client, so this one is no longer needed.
		client.Close()
	}
	return err
}

// watch is the polling loop behind Watch, with its dependencies injected so
// it can be unit-tested without a database or real time.
//
// It returns nil after reporting a change to watcher, or ctx.Err() when the
// context is cancelled. It never returns because of a fetch error.
func watch(
	ctx context.Context,
	currentConfig *sysconf.OtelConfig,
	fetch fetchFunc,
	watcher confmap.WatcherFunc,
	interval, maxBackoff time.Duration,
	sleep sleepFunc,
) error {
	backoff := interval
	failures := 0
	for {
		if err := ctx.Err(); err != nil {
			slog.Debug("watch context done", "error", err)
			return err
		}

		newConfig, err := fetch(ctx)
		if err != nil {
			failures++
			slog.Error("failed to get config, will retry",
				"error", err,
				"consecutive_failures", failures,
				"retry_in", backoff)
			if !sleep(ctx, backoff) {
				return ctx.Err()
			}
			backoff = min(backoff*2, maxBackoff)
			continue
		}
		if failures > 0 {
			slog.Info("config polling recovered", "after_failures", failures)
			failures = 0
			backoff = interval
		}

		if !currentConfig.Equals(newConfig) {
			slog.Info("config change detected, triggering reload",
				"old_mode", currentConfig.Mode,
				"new_mode", newConfig.Mode,
				"old_metrics_endpoint", currentConfig.MetricsEndpoint.Endpoint,
				"new_metrics_endpoint", newConfig.MetricsEndpoint.Endpoint,
				"old_traces_endpoint", currentConfig.TracesEndpoint.Endpoint,
				"new_traces_endpoint", newConfig.TracesEndpoint.Endpoint,
				"old_logs_endpoint", currentConfig.LogsEndpoint.Endpoint,
				"new_logs_endpoint", newConfig.LogsEndpoint.Endpoint)
			watcher(&confmap.ChangeEvent{Error: nil})
			return nil
		}

		if !sleep(ctx, interval) {
			return ctx.Err()
		}
	}
}

// sleepWithContext blocks for d, or until ctx is done, whichever comes first.
func sleepWithContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
