package biz

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/data"
)

type EnvironmentCommandUsecase struct {
	repo         EnvironmentRepo
	provisioners EnvironmentProvisioners
	runners      RunnerRepo
	cpuLimiter   AppRunnerEnvCPULimiter
	reconciler   *EnvironmentReconciler
	destroyer    *EnvironmentDestroyer
	converge     EnvironmentConvergeRequester
	placement    EnvironmentPlacement
	logger       *slog.Logger
}

type EnvironmentCommandUsecaseParams struct {
	Environments EnvironmentRepo
	Provisioners EnvironmentProvisioners
	Runners      RunnerRepo
	Reconciler   *EnvironmentReconciler
	Destroyer    *EnvironmentDestroyer
	Converge     EnvironmentConvergeRequester
	CPULimiter   AppRunnerEnvCPULimiter
	Placement    EnvironmentPlacement
	Logger       *slog.Logger
}

func NewEnvironmentCommandUsecase(params EnvironmentCommandUsecaseParams) *EnvironmentCommandUsecase {
	return &EnvironmentCommandUsecase{
		repo:         params.Environments,
		provisioners: params.Provisioners,
		runners:      params.Runners,
		cpuLimiter:   params.CPULimiter,
		reconciler:   params.Reconciler,
		destroyer:    params.Destroyer,
		converge:     params.Converge,
		placement:    params.Placement,
		logger:       params.Logger,
	}
}

func (uc *EnvironmentCommandUsecase) commitWithQuota(
	ctx context.Context,
	mutate func(context.Context, EnvironmentTxRepo, appdeploy.MilliCPU) error,
) error {
	cpuLimit, err := licenseCPULimit(ctx, uc.cpuLimiter)
	if err != nil {
		return err
	}
	return data.WithTx(ctx, uc.repo, func(ctx context.Context, tx EnvironmentTxRepo) error {
		return mutate(ctx, tx, cpuLimit)
	})
}

func (uc *EnvironmentCommandUsecase) tryReconcile(ctx context.Context, id uuid.UUID) {
	if err := uc.reconciler.Reconcile(ctx, id); err != nil {
		uc.logger.WarnContext(ctx, "environment reconcile deferred to convergence worker",
			"environment_id", id, "err", err)
		uc.converge.RequestEnvironmentConverge(id)
	}
}

func (uc *EnvironmentCommandUsecase) reconcileAndReload(ctx context.Context, env *Environment) (*Environment, error) {
	uc.tryReconcile(ctx, env.ID)
	settled, err := uc.repo.Get(ctx, env.ID)
	if err != nil {
		uc.logger.WarnContext(ctx, "environment committed but could not be read back",
			"environment_id", env.ID, "err", err)
		return env, nil
	}
	return settled, nil
}

func (uc *EnvironmentCommandUsecase) place(cmd CreateEnvironmentCmd) CreateEnvironmentCmd {
	if cmd.Backend == "" {
		cmd.Backend = uc.placement.Backend
	}
	cmd.Namespace = strings.TrimSpace(cmd.Namespace)
	if cmd.Backend == appdeploy.EnvironmentBackendKubernetes && cmd.Namespace == "" {
		cmd.Namespace = uc.placement.Namespace
	}
	return cmd
}

func (uc *EnvironmentCommandUsecase) Create(ctx context.Context, cmd CreateEnvironmentCmd) (*Environment, error) {
	cmd = uc.place(cmd)
	if err := validateCreateEnvironment(cmd); err != nil {
		return nil, err
	}
	if cmd.Backend == appdeploy.EnvironmentBackendKubernetes &&
		!uc.placement.ArbitraryNamespaceEnabled && cmd.Namespace != uc.placement.Namespace {
		return nil, ErrInvalidEnvironmentNamespace
	}
	provisioner, err := provisionerForBackend(uc.provisioners, cmd.Backend)
	if err != nil {
		return nil, err
	}
	now := timeNow()
	e := &Environment{
		ID:                 uuid.New(),
		Name:               cmd.Name,
		Description:        cmd.Description,
		Mode:               cmd.Mode,
		Backend:            cmd.Backend,
		Namespace:          cmd.Namespace,
		CPUPool:            cmd.CPUPool,
		MaxMemoryMiB:       cmd.MaxMemoryMiB,
		Status:             appdeploy.EnvironmentStatusPending,
		AssignmentRevision: 1,
		Version:            1,
		CreatedBy:          cmd.CreatedBy,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := uc.commitWithQuota(ctx, func(ctx context.Context, tx EnvironmentTxRepo, cpuLimit appdeploy.MilliCPU) error {
		return tx.Create(ctx, e, cpuLimit)
	}); err != nil {
		return nil, err
	}
	if provisioner == nil {
		return e, nil
	}
	return uc.reconcileAndReload(ctx, e)
}

func (uc *EnvironmentCommandUsecase) Update(ctx context.Context, cmd UpdateEnvironmentCmd) (*Environment, error) {
	if err := cmd.Validate(); err != nil {
		return nil, err
	}

	var change EnvironmentChange
	if err := uc.commitWithQuota(ctx, func(ctx context.Context, tx EnvironmentTxRepo, cpuLimit appdeploy.MilliCPU) error {
		var err error
		if cmd.CPUPool != nil {
			change, err = tx.UpdateWithinAppRunnerCPUQuota(ctx, cmd, cpuLimit)
		} else {
			change, err = tx.Update(ctx, cmd)
		}
		return err
	}); err != nil {
		return nil, err
	}
	updated := &change.To
	if !change.RunnerSpecChanged() {
		return updated, nil
	}
	return uc.reconcileAndReload(ctx, updated)
}

func (uc *EnvironmentCommandUsecase) RetryBootstrap(ctx context.Context, id uuid.UUID) (*Environment, error) {
	if id == uuid.Nil {
		return nil, ErrInvalidArgument
	}
	environment, err := uc.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if _, err := provisionerForBackend(uc.provisioners, environment.Backend); err != nil {
		return nil, err
	}
	if err := uc.commitWithQuota(ctx, func(ctx context.Context, tx EnvironmentTxRepo, cpuLimit appdeploy.MilliCPU) error {
		environment, err = tx.RetryFailedWithinAppRunnerCPUQuota(ctx, id, cpuLimit)
		return err
	}); err != nil {
		return nil, err
	}
	return uc.reconcileAndReload(ctx, environment)
}

func (uc *EnvironmentCommandUsecase) Delete(ctx context.Context, id uuid.UUID) error {
	return uc.destroyer.Destroy(ctx, id)
}

// TestConnection actively probes infrastructure or runner connectivity.
func (uc *EnvironmentCommandUsecase) TestConnection(ctx context.Context, environmentID uuid.UUID) (ConnectionResult, error) {
	env, err := uc.repo.Get(ctx, environmentID)
	if err != nil {
		return ConnectionResult{}, err
	}
	provisioner, err := provisionerForBackend(uc.provisioners, env.Backend)
	if err != nil {
		return ConnectionResult{}, err
	}
	if provisioner == nil {
		return uc.testRegisteredRunner(ctx, env)
	}
	return provisioner.TestConnection(ctx, environmentSpecFromEnvironment(env))
}

// External backend: nothing to dial, so connectivity means a runner has registered.
func (uc *EnvironmentCommandUsecase) testRegisteredRunner(ctx context.Context, env *Environment) (ConnectionResult, error) {
	if env.Mode != appdeploy.EnvironmentModeShared {
		return ConnectionResult{}, ErrRunnerRegistrationNotAllowed
	}
	runner, err := uc.runners.GetByOwner(ctx, RunnerOwnerTypeEnvironment, env.ID)
	if errors.Is(err, ErrRunnerNotFound) {
		return ConnectionResult{Message: "AppRunner has not been registered"}, nil
	}
	if err != nil {
		return ConnectionResult{}, err
	}
	if runner.LastConnectedAt == nil {
		return ConnectionResult{Message: "waiting for AppRunner to register"}, nil
	}
	return ConnectionResult{OK: true, Message: "AppRunner is registered"}, nil
}
