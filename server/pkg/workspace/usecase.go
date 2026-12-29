package workspace

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data"
)

type WorkspaceCommonUsecase struct {
	repo           WorkspaceRepo
	permissionRepo WorkspacePermissionRepo
	logger         *slog.Logger
}

func NewWorkspaceCommonUsecase(repo WorkspaceRepo, permissionRepo WorkspacePermissionRepo, logger *slog.Logger) *WorkspaceCommonUsecase {
	return &WorkspaceCommonUsecase{repo: repo, permissionRepo: permissionRepo, logger: logger}
}

func (uc *WorkspaceCommonUsecase) Get(ctx context.Context, id string) (*Workspace, error) {
	return uc.repo.FindByID(ctx, id)
}

// IsActive reports whether the workspace is live (normal status). A missing
// workspace is reported as inactive rather than an error so the runner-control
// path treats a deleted tenant as simply not serving.
func (uc *WorkspaceCommonUsecase) IsActive(ctx context.Context, workspaceID uuid.UUID) (bool, error) {
	w, err := uc.repo.FindByID(ctx, workspaceID.String())
	if err != nil {
		if data.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	return w.IsActive(), nil
}

func (uc *WorkspaceCommonUsecase) List(ctx context.Context, selector Selector) ([]*Workspace, error) {
	return uc.repo.ListWithoutPagination(ctx, selector)
}

func (uc *WorkspaceCommonUsecase) ListPaginated(ctx context.Context, op ListOption) ([]*Workspace, *Pagination, error) {
	return uc.repo.ListAll(ctx, op)
}

func (uc *WorkspaceCommonUsecase) GetWorkspacePermission(ctx context.Context, workspaceID string) (*WorkspacePermission, error) {
	return uc.permissionRepo.GetByWorkspaceID(ctx, workspaceID)
}

func (uc *WorkspaceCommonUsecase) UpdateWorkspacePermission(ctx context.Context, workspaceID string, permission *WorkspacePermission) (*WorkspacePermission, error) {
	return uc.permissionRepo.Update(ctx, permission)
}

func (uc *WorkspaceCommonUsecase) DeleteWorkspacePermission(ctx context.Context, workspaceID string) error {
	return uc.permissionRepo.Delete(ctx, workspaceID)
}
