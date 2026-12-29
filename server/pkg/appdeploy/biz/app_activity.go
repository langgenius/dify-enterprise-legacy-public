package biz

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

type AppEnvironmentActivity struct {
	EnvironmentID   string
	InvocationCount int64
	ErrorCount      int64
	LastInvokedAt   *time.Time
}

type AppActivity struct {
	Since        time.Time
	Environments []AppEnvironmentActivity
}

// PRD: errors are every run except these, so in-flight runs count as errors.
var appActivityCleanStatuses = []AppRunnerLogStatus{AppRunnerLogStatusSucceeded, AppRunnerLogStatusStopped}

// ManagedAppActivity leaves the built-in environment out: Dify reports it.
func (uc *AppRunnerLogUsecase) ManagedAppActivity(ctx context.Context, appID uuid.UUID) (AppActivity, error) {
	now := timeNow()
	window := AppRunnerLogSelector{
		AppIDIn: []uuid.UUID{appID},
		Since:   now.Add(-RecentActivityWindow),
		Until:   now,
	}
	lookback := window
	lookback.Since = uc.lookback.Start(now)

	managed, err := uc.managedActivity(ctx, window, lookback)
	if err != nil {
		return AppActivity{}, fmt.Errorf("app activity: %w", err)
	}
	activity := AppActivity{Since: window.Since}
	for _, id := range managed.environmentIDs() {
		activity.Environments = append(activity.Environments, managed.activity(id))
	}
	return activity, nil
}

type appActivityTally struct {
	invocations map[string]int64
	clean       map[string]int64
	latest      map[string]time.Time
}

func (t appActivityTally) environmentIDs() []string {
	return slices.Sorted(maps.Keys(t.latest))
}

func (t appActivityTally) activity(environmentID string) AppEnvironmentActivity {
	total := t.invocations[environmentID]
	errors := min(max(total-t.clean[environmentID], 0), total)
	out := AppEnvironmentActivity{
		EnvironmentID:   environmentID,
		InvocationCount: total,
		ErrorCount:      errors,
	}
	if latest, ok := t.latest[environmentID]; ok {
		out.LastInvokedAt = &latest
	}
	return out
}

func (uc *AppRunnerLogUsecase) managedActivity(
	ctx context.Context,
	window, lookback AppRunnerLogSelector,
) (appActivityTally, error) {
	window.Scope, lookback.Scope = AppRunnerLogScopeManaged, AppRunnerLogScopeManaged
	clean := window
	clean.StatusIn = appActivityCleanStatuses

	var tally appActivityTally
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() (err error) {
		tally.invocations, err = uc.stores.managed.CountByEnvironment(groupCtx, window)
		return err
	})
	group.Go(func() (err error) {
		tally.clean, err = uc.stores.managed.CountByEnvironment(groupCtx, clean)
		return err
	})
	group.Go(func() (err error) {
		tally.latest, err = uc.stores.managed.LatestByEnvironment(groupCtx, lookback)
		return err
	})
	return tally, group.Wait()
}

type AppInvocationQuery struct {
	AppIDs       []uuid.UUID
	WorkspaceIDs []uuid.UUID
}

// Keyed by app, then by environment ID. Built-in calls are Dify's to report and never appear.
type AppInvocations map[uuid.UUID]map[string]int64

func (uc *AppRunnerLogUsecase) ManagedAppInvocations(ctx context.Context, query AppInvocationQuery) (AppInvocations, error) {
	now := timeNow()
	sel := AppRunnerLogSelector{
		AppIDIn:       query.AppIDs,
		WorkspaceIDIn: environmentIDStrings(query.WorkspaceIDs),
		Since:         now.Add(-RecentActivityWindow),
		Until:         now,
	}
	out, err := uc.stores.managed.CountByAppEnvironment(ctx, sel)
	if err != nil {
		return nil, fmt.Errorf("app invocations: %w", err)
	}
	if out == nil {
		out = AppInvocations{}
	}
	return out, nil
}
