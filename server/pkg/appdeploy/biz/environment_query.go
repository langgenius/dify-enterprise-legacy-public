package biz

import (
	"context"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

type EnvironmentQueryUsecase struct {
	repo      EnvironmentRepo
	placement EnvironmentPlacement
}

func NewEnvironmentQueryUsecase(repo EnvironmentRepo, placement EnvironmentPlacement) *EnvironmentQueryUsecase {
	return &EnvironmentQueryUsecase{
		repo:      repo,
		placement: placement,
	}
}

func (uc *EnvironmentQueryUsecase) DefaultBackend() appdeploy.EnvironmentBackend {
	return uc.placement.Backend
}

func (uc *EnvironmentQueryUsecase) AppRunnerEnvCPUAllocated(ctx context.Context) (appdeploy.MilliCPU, error) {
	return uc.repo.AppRunnerEnvCPUAllocated(ctx)
}

// Get hides an environment that deletion has already fenced; see
// EnvironmentDestroyer.Destroy and EnvironmentDeletionTxRepo.FenceEnvironmentDeletion.
func (uc *EnvironmentQueryUsecase) Get(ctx context.Context, id uuid.UUID) (*Environment, error) {
	env, err := uc.GetIncludingDeleting(ctx, id)
	if err != nil {
		return nil, err
	}
	if env.Status == appdeploy.EnvironmentStatusDeleting {
		return nil, ErrEnvironmentNotFound
	}
	return env, nil
}

// GetIncludingDeleting serves the surfaces that would rather let a tenant finish
// what it started than turn an in-flight teardown into a 404.
func (uc *EnvironmentQueryUsecase) GetIncludingDeleting(ctx context.Context, id uuid.UUID) (*Environment, error) {
	return uc.repo.Get(ctx, id)
}

func (uc *EnvironmentQueryUsecase) List(ctx context.Context, filter ListEnvironmentsFilter) ([]*Environment, error) {
	return uc.repo.List(ctx, filter)
}

func (uc *EnvironmentQueryUsecase) ListPaged(ctx context.Context, filter ListEnvironmentsFilter, page pagination.PageOption) ([]*Environment, int, error) {
	return uc.repo.ListPaged(ctx, filter, page)
}

// ListUnfinished lists the environments a crash left mid-provision or
// mid-teardown, so a sweep can resume them.
func (uc *EnvironmentQueryUsecase) ListUnfinished(ctx context.Context) ([]*Environment, error) {
	return uc.repo.ListUnfinished(ctx)
}

func (uc *EnvironmentQueryUsecase) ListReadyEnvironmentIDs(ctx context.Context) ([]uuid.UUID, error) {
	return uc.repo.ListReadyEnvironmentIDs(ctx)
}
