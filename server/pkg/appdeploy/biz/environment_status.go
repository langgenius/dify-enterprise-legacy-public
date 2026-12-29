package biz

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

// environmentTransitions is the whole Environment.Status contract: a status may
// only move to one of its listed successors.
//
//	pending  -> ready      provisioned, and the runner proved it is reachable
//	pending  -> failed     terminal bootstrap error, operator must act
//	failed   -> pending    operator retried
//	*        -> deleting   terminal; no fence
//
// Three writers move an environment between statuses, each fencing the move a
// different way, because each has a different thing to protect:
//
//	transitionEnvironment                               below, fenced on the version the caller read
//	EnvironmentDeletionTxRepo.FenceEnvironmentDeletion  terminal; no fence, nothing may outrank a delete
//	EnvironmentTxRepo.RetryFailed…CPUQuota              failed -> pending, fenced by its own WHERE under the quota lock
//
// A fourth site writes a status without transitioning: Create inserts pending.
// TestEnvironmentStatusWritersAreDocumented pins this list, so a new writer
// fails that test.
var environmentTransitions = map[appdeploy.EnvironmentStatus][]appdeploy.EnvironmentStatus{
	appdeploy.EnvironmentStatusPending: {
		appdeploy.EnvironmentStatusReady,
		appdeploy.EnvironmentStatusFailed,
		appdeploy.EnvironmentStatusDeleting,
	},
	appdeploy.EnvironmentStatusReady: {
		appdeploy.EnvironmentStatusDeleting,
	},
	appdeploy.EnvironmentStatusFailed: {
		appdeploy.EnvironmentStatusPending,
		appdeploy.EnvironmentStatusDeleting,
	},
	// Deleting is terminal: the row goes away rather than moving on.
	appdeploy.EnvironmentStatusDeleting: nil,
}

func environmentCanTransition(from, to appdeploy.EnvironmentStatus) bool {
	return slices.Contains(environmentTransitions[from], to)
}

// environmentAcceptsRuntime reports whether runners may exchange tokens, take
// assignments, load revisions and resolve run files here.
//
// Pending counts, and that is the point: a runner dialling in and applying its
// first assignment is exactly how a pending environment proves itself ready, so
// refusing it would deadlock the proof. Failed and deleting refuse everything.
func environmentAcceptsRuntime(env *Environment) bool {
	switch env.Status {
	case appdeploy.EnvironmentStatusFailed, appdeploy.EnvironmentStatusDeleting:
		return false
	default:
		return true
	}
}

// requireRuntimeEnvironment is the gate every runner-facing usecase shares:
// load the environment and refuse it unless runners may work there.
func requireRuntimeEnvironment(ctx context.Context, repo EnvironmentRepo, environmentID uuid.UUID) error {
	environment, err := repo.Get(ctx, environmentID)
	if err != nil {
		return err
	}
	if !environmentAcceptsRuntime(environment) {
		return ErrEnvironmentNotReady
	}
	return nil
}

// EnvironmentDividesCPUPool reports whether an environment hands its CPU pool
// out per deployment rather than giving it whole to one runner.
//
// Only an isolated environment does: it runs a runner per deployment, so the
// pool has to be split. Everywhere else every deployment shares the single
// environment-level runner, and a per-deployment share would mean nothing — the
// column still exists on those rows with an unread default.
func EnvironmentDividesCPUPool(mode appdeploy.EnvironmentMode) bool {
	return mode == appdeploy.EnvironmentModeIsolated
}

// environmentAwaitsRunnerProof reports whether readiness is something a runner
// has to demonstrate rather than something provisioning can settle on its own.
// Only a shared environment runs an environment-level runner; an isolated one
// creates runners per deployment, so nothing environment-wide is left to prove.
func environmentAwaitsRunnerProof(env *Environment) bool {
	return env.Mode == appdeploy.EnvironmentModeShared
}

// transitionEnvironment fences on the version the caller observed, so a
// concurrent writer makes it fail instead of overwriting a newer decision.
func transitionEnvironment(
	ctx context.Context,
	repo EnvironmentRepo,
	env *Environment,
	to appdeploy.EnvironmentStatus,
	message string,
	lastErr *EnvironmentError,
) error {
	if !environmentCanTransition(env.Status, to) {
		return fmt.Errorf("invalid environment status transition: %s -> %s", env.Status, to)
	}
	return repo.CASStatus(ctx, env.ID, env.Version, to, message, lastErr)
}
