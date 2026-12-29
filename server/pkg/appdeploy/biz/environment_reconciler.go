package biz

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/data"
)

// statusWriteTimeout bounds the status write that follows a provisioner call,
// so a caller who has already given up cannot leave the outcome unrecorded.
const statusWriteTimeout = 5 * time.Second

type EnvironmentSpec struct {
	EnvironmentID uuid.UUID
	RunnerID      uuid.UUID
	Name          string
	Mode          appdeploy.EnvironmentMode
	Backend       appdeploy.EnvironmentBackend
	Namespace     string
	CPU           appdeploy.MilliCPU
	MaxMemoryMiB  *int64
	Version       int
}

type EnvironmentProvisioner interface {
	Backend() appdeploy.EnvironmentBackend
	CheckEnvironmentAccess(ctx context.Context, spec EnvironmentSpec) error
	ReconcileEnvironment(ctx context.Context, spec EnvironmentSpec) error
	TeardownEnvironment(ctx context.Context, spec EnvironmentSpec) error
	TestConnection(ctx context.Context, spec EnvironmentSpec) (ConnectionResult, error)
}

type EnvironmentProvisioners map[appdeploy.EnvironmentBackend]EnvironmentProvisioner

type IsolatedRunnerProvisioner interface {
	Backend() appdeploy.EnvironmentBackend
	ReconcileRunners(ctx context.Context, spec EnvironmentSpec) error
}

type IsolatedRunnerProvisioners map[appdeploy.EnvironmentBackend]IsolatedRunnerProvisioner

type EnvironmentReconciler struct {
	repo         EnvironmentRepo
	runners      RunnerRepo
	provisioners EnvironmentProvisioners
	logger       *slog.Logger
}

func NewEnvironmentReconciler(
	repo EnvironmentRepo,
	runners RunnerRepo,
	provisioners EnvironmentProvisioners,
	logger *slog.Logger,
) *EnvironmentReconciler {
	return &EnvironmentReconciler{
		repo:         repo,
		runners:      runners,
		provisioners: provisioners,
		logger:       logger,
	}
}

// Reconcile provisions pending environments and re-applies ready environments.
// Its status write is version-fenced, so concurrent reconciliations are safe.
func (uc *EnvironmentReconciler) Reconcile(ctx context.Context, envID uuid.UUID) error {
	if envID == uuid.Nil {
		return nil
	}
	env, err := uc.repo.Get(ctx, envID)
	if err != nil {
		return err
	}
	switch env.Status {
	case appdeploy.EnvironmentStatusPending:
		return uc.bootstrap(ctx, env)
	case appdeploy.EnvironmentStatusReady:
		// An isolated environment runs no environment-level runner, so there is
		// nothing to re-apply.
		if env.Mode == appdeploy.EnvironmentModeIsolated {
			return nil
		}
		return uc.converge(ctx, env)
	default:
		return nil
	}
}

func (uc *EnvironmentReconciler) bootstrap(ctx context.Context, env *Environment) error {
	provisioner, spec, err := uc.ensureSharedRunnerSpec(ctx, env)
	if err != nil || provisioner == nil {
		return err
	}
	applyErr := provisioner.CheckEnvironmentAccess(ctx, spec)
	if applyErr == nil {
		applyErr = provisioner.ReconcileEnvironment(ctx, spec)
	}
	if applyErr != nil {
		return uc.recordProvisionFailure(ctx, env, applyErr)
	}
	// Shared environments remain pending until their runner proves readiness.
	if environmentAwaitsRunnerProof(env) {
		return nil
	}
	if err := uc.writeStatusDetached(ctx, env, appdeploy.EnvironmentStatusReady, "provisioned", nil); err != nil {
		uc.logger.WarnContext(ctx, "environment ready status lost a race", "env_id", env.ID, "err", err)
	}
	return nil
}

func (uc *EnvironmentReconciler) converge(ctx context.Context, env *Environment) error {
	provisioner, spec, err := uc.ensureSharedRunnerSpec(ctx, env)
	if err != nil || provisioner == nil {
		return err
	}
	return provisioner.ReconcileEnvironment(ctx, spec)
}

func (uc *EnvironmentReconciler) ensureSharedRunnerSpec(
	ctx context.Context,
	env *Environment,
) (EnvironmentProvisioner, EnvironmentSpec, error) {
	provisioner, err := provisionerForBackend(uc.provisioners, env.Backend)
	if err != nil || provisioner == nil {
		return nil, EnvironmentSpec{}, err
	}
	runner, err := uc.ensureSharedRunner(ctx, env)
	if err != nil {
		return nil, EnvironmentSpec{}, err
	}
	spec := environmentSpecFromEnvironment(env)
	if runner != nil {
		spec.RunnerID = runner.ID
	}
	return provisioner, spec, nil
}

func (uc *EnvironmentReconciler) recordProvisionFailure(ctx context.Context, env *Environment, cause error) error {
	failure, ok := AsBootstrapError(cause)
	if !ok {
		uc.logger.ErrorContext(ctx, "environment provision internal error", "env_id", env.ID, "err", cause)
		return cause
	}
	if !failure.Code.IsTerminal() {
		uc.logger.InfoContext(ctx, "environment provision failed, will retry",
			"env_id", env.ID, "code", failure.Code, "message", failure.Message)
		return cause
	}
	lastErr := &EnvironmentError{Code: string(failure.Code), Message: failure.Message}
	if err := uc.writeStatusDetached(ctx, env, appdeploy.EnvironmentStatusFailed, failure.Message, lastErr); err != nil {
		uc.logger.WarnContext(ctx, "environment failed status lost a race", "env_id", env.ID, "err", err)
	}
	return nil
}

// writeStatusDetached detaches the bounded status write after cluster work has completed.
func (uc *EnvironmentReconciler) writeStatusDetached(
	ctx context.Context,
	env *Environment,
	status appdeploy.EnvironmentStatus,
	message string,
	lastError *EnvironmentError,
) error {
	ctx, cancel := detachedWriteContext(ctx, statusWriteTimeout)
	defer cancel()
	return transitionEnvironment(ctx, uc.repo, env, status, message, lastError)
}

func (uc *EnvironmentReconciler) ensureSharedRunner(ctx context.Context, env *Environment) (*Runner, error) {
	if env.Mode != appdeploy.EnvironmentModeShared || env.Backend != appdeploy.EnvironmentBackendKubernetes {
		return nil, nil
	}
	var runner *Runner
	err := data.WithTx(ctx, uc.runners, func(ctx context.Context, txRunners RunnerTxRepo) error {
		var err error
		runner, err = txRunners.GetOrCreate(ctx, CreateRunnerCmd{
			OwnerType:     RunnerOwnerTypeEnvironment,
			OwnerID:       env.ID,
			EnvironmentID: env.ID,
		})
		return err
	})
	return runner, err
}

func environmentSpecFromEnvironment(env *Environment) EnvironmentSpec {
	return EnvironmentSpec{
		EnvironmentID: env.ID,
		Name:          env.Name,
		Mode:          env.Mode,
		Backend:       env.Backend,
		Namespace:     env.Namespace,
		CPU:           env.CPUPool,
		MaxMemoryMiB:  env.MaxMemoryMiB,
		Version:       env.Version,
	}
}
