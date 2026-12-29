package biz

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type IsolatedDeploymentTarget struct {
	RunnerID     uuid.UUID
	TenantID     uuid.UUID
	DeploymentID uuid.UUID
	AppID        uuid.UUID
	// IsolatedCPU is the owning deployment's share of the environment pool.
	IsolatedCPU appdeploy.MilliCPU
	// MaxMemoryMiB is the owning deployment's choice for its runner.
	MaxMemoryMiB *int64
}

type IsolatedRunnerReconciler struct {
	environments EnvironmentRepo
	provisioners IsolatedRunnerProvisioners
	failures     RunnerProvisionFailureRecorder
	logger       *slog.Logger
}

func NewIsolatedRunnerReconciler(
	environments EnvironmentRepo,
	provisioners IsolatedRunnerProvisioners,
	failures RunnerProvisionFailureRecorder,
	logger *slog.Logger,
) *IsolatedRunnerReconciler {
	return &IsolatedRunnerReconciler{
		environments: environments,
		provisioners: provisioners,
		failures:     failures,
		logger:       logger,
	}
}

// Reconcile brings the environment's per-deployment runners in line with the
// deployments that are currently serving, preparing or retiring a revision.
// Applying is idempotent, so concurrent runs converge on the same set.
func (uc *IsolatedRunnerReconciler) Reconcile(ctx context.Context, environmentID uuid.UUID) error {
	if environmentID == uuid.Nil {
		return nil
	}
	return uc.reconcileOnce(ctx, environmentID)
}

func (uc *IsolatedRunnerReconciler) reconcileOnce(ctx context.Context, environmentID uuid.UUID) error {
	env, err := uc.environments.Get(ctx, environmentID)
	if err != nil {
		return fmt.Errorf("load environment: %w", err)
	}
	if env.Status != appdeploy.EnvironmentStatusReady || env.Mode != appdeploy.EnvironmentModeIsolated {
		return nil
	}
	provisioner, err := provisionerForBackend(uc.provisioners, env.Backend)
	if err != nil || provisioner == nil {
		return err
	}
	if err := provisioner.ReconcileRunners(ctx, environmentSpecFromEnvironment(env)); err != nil {
		if recordErr := uc.recordFailure(ctx, env.ID, err); recordErr != nil {
			return errors.Join(err, fmt.Errorf("record runner provision failure: %w", recordErr))
		}
		return err
	}
	// The runners were applied against a snapshot read before the call. Re-read so
	// an environment torn down underneath it is reported rather than answered with
	// a success that describes runners of a deleted environment.
	_, err = uc.environments.Get(ctx, environmentID)
	return err
}

func (uc *IsolatedRunnerReconciler) recordFailure(ctx context.Context, environmentID uuid.UUID, provisionErr error) error {
	var recordErrs []error
	for _, isolatedErr := range IsolatedProvisionErrors(provisionErr) {
		if isolatedErr.DeploymentID == uuid.Nil || isolatedErr.Kind == "" {
			continue
		}
		failure := RunnerProvisionFailure{
			EnvironmentID: environmentID,
			DeploymentID:  isolatedErr.DeploymentID,
			Kind:          isolatedErr.Kind,
			Message:       isolatedErr.Error(),
		}
		if err := uc.failures.RecordRunnerProvisionFailure(ctx, failure); err != nil {
			recordErrs = append(recordErrs, err)
		}
	}
	return errors.Join(recordErrs...)
}
