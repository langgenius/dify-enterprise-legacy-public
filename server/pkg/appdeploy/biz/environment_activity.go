package biz

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// EnvironmentActivity reports a numerator and a denominator rather than a rate,
// because an environment nothing called and an environment nothing failed on
// are different answers a single percentage cannot tell apart.
type EnvironmentActivity struct {
	EnvironmentID         uuid.UUID
	InvocationCount       int64
	FailedInvocationCount int64
	FailedDeploymentCount int64
	DeployedAppCount      int64
}

type EnvironmentActivityQuery struct {
	EnvironmentIDs []uuid.UUID
	Since          time.Time
	Until          time.Time
}

type EnvironmentActivityUsecase struct {
	logs        AppRunnerLogRepo
	operations  DeploymentOperationRepo
	deployments DeploymentRepo
	lookback    AppRunnerLogLookback
}

func NewEnvironmentActivityUsecase(
	logs AppRunnerLogRepo,
	operations DeploymentOperationRepo,
	deployments DeploymentRepo,
	lookback AppRunnerLogLookback,
) *EnvironmentActivityUsecase {
	return &EnvironmentActivityUsecase{
		logs:        logs,
		operations:  operations,
		deployments: deployments,
		lookback:    lookback,
	}
}

func (uc *EnvironmentActivityUsecase) List(
	ctx context.Context,
	query EnvironmentActivityQuery,
) ([]EnvironmentActivity, error) {
	selector := AppRunnerLogSelector{
		Scope:           AppRunnerLogScopeManaged,
		EnvironmentIDIn: environmentIDStrings(query.EnvironmentIDs),
		Since:           query.Since,
		Until:           query.Until,
	}
	// A window the lookback closed leaves every tally at zero, which is what
	// this report already says about an environment nothing called, so there is
	// nothing here to short-circuit.
	selector, err := selector.validate("environment activity", uc.lookback)
	if err != nil {
		return nil, err
	}
	invocations, err := uc.logs.CountByEnvironment(ctx, selector)
	if err != nil {
		return nil, fmt.Errorf("environment activity: count invocations: %w", err)
	}
	selector.StatusIn = []AppRunnerLogStatus{AppRunnerLogStatusFailed}
	failedInvocations, err := uc.logs.CountByEnvironment(ctx, selector)
	if err != nil {
		return nil, fmt.Errorf("environment activity: count failed invocations: %w", err)
	}
	// The clamped window, not the requested one: a row of this report puts its
	// tallies side by side, so they all have to count the same stretch of time.
	failedDeployments, err := uc.operations.CountByEnvironment(ctx, DeploymentOperationSelector{
		EnvironmentIDs: query.EnvironmentIDs,
		Statuses:       []DeploymentOperationStatus{DeploymentOperationStatusFailed},
		Since:          &selector.Since,
		Until:          &selector.Until,
	})
	if err != nil {
		return nil, fmt.Errorf("environment activity: count failed deployments: %w", err)
	}

	ids := query.EnvironmentIDs
	if len(ids) == 0 {
		ids = environmentActivityIDs(invocations, failedDeployments)
	}
	deployedApps, err := uc.deployments.PoolUsageByEnvironment(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("environment activity: count deployed apps: %w", err)
	}
	out := make([]EnvironmentActivity, 0, len(ids))
	for _, id := range ids {
		out = append(out, EnvironmentActivity{
			EnvironmentID:         id,
			InvocationCount:       invocations[id.String()],
			FailedInvocationCount: failedInvocations[id.String()],
			FailedDeploymentCount: failedDeployments[id],
			DeployedAppCount:      int64(deployedApps[id].AppCount),
		})
	}
	return out, nil
}

func environmentIDStrings(ids []uuid.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.String())
	}
	return out
}

// environmentActivityIDs answers an unfiltered request with the environments
// something actually happened in, since neither tally names the quiet ones.
func environmentActivityIDs(
	invocations map[string]int64,
	failedDeployments map[uuid.UUID]int64,
) []uuid.UUID {
	seen := make(map[uuid.UUID]bool, len(invocations)+len(failedDeployments))
	ids := make([]uuid.UUID, 0, len(invocations)+len(failedDeployments))
	for raw := range invocations {
		id, err := uuid.Parse(raw)
		if err != nil || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	for id := range failedDeployments {
		if seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}
