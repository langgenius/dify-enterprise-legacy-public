package biz

import (
	"context"
	"log/slog"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
)

type AdminGroupRepo interface {
	Create(ctx context.Context, name string) (*AdminGroup, error)
	FindByID(ctx context.Context, id string) (*AdminGroup, error)
	FindByName(ctx context.Context, name string) (*AdminGroup, error)
	ExistsByName(ctx context.Context, name string) (bool, error)
	ExistsByID(ctx context.Context, id string) (bool, error)
	ListAll(ctx context.Context, op ListOption) ([]*AdminGroup, int, error)
	ListFilter(ctx context.Context, selector []predicate.MemberGroup, startIndex, count int) ([]*AdminGroup, int, error)
	Update(ctx context.Context, g *AdminGroup) (*AdminGroup, error)
	Delete(ctx context.Context, id string) error
	GetMaxOrderIndex(ctx context.Context) (int, error)
}

type AdminGroup struct {
	ID        string
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type AdminGroupUsecase struct {
	gmRepo    AdminGroupMemberRepo
	groupRepo AdminGroupRepo
	logger    *slog.Logger
}

func NewAdminGroupUsecase(repo AdminGroupRepo, gmRepo AdminGroupMemberRepo, logger *slog.Logger) *AdminGroupUsecase {
	return &AdminGroupUsecase{
		groupRepo: repo,
		gmRepo:    gmRepo,
		logger:    logger,
	}
}

func (uc *AdminGroupUsecase) Create(ctx context.Context, name string) (*AdminGroup, error) {
	// Optimistic approach: try creation first
	group, err := uc.groupRepo.Create(ctx, name)
	if err == nil {
		return group, nil
	}

	// Handle race condition: check if creation failed due to duplicate name
	exists, checkErr := uc.groupRepo.ExistsByName(ctx, name)
	if checkErr != nil {
		uc.logger.Error("failed to check if group exists after create failure", "error", checkErr.Error())
		uc.logger.Error("failed to create group", "error", err)
		return nil, err
	}

	if exists {
		return nil, errors.ErrorAdminGroupAlreadyExists
	}

	uc.logger.Error("failed to create group", "error", err)
	return nil, err
}

func (uc *AdminGroupUsecase) Get(ctx context.Context, id string) (*AdminGroup, error) {
	group, err := uc.groupRepo.FindByID(ctx, id)
	if data.IsNotFound(err) {
		return nil, errors.ErrorAdminGroupNotFound
	}
	if err != nil {
		uc.logger.Error("failed to get group", "error", err)
		return nil, err
	}
	return group, nil
}

func (uc *AdminGroupUsecase) List(ctx context.Context, op ListOption) ([]*AdminGroup, int, error) {
	groups, total, err := uc.groupRepo.ListAll(ctx, op)
	if err != nil {
		uc.logger.Error("failed to list groups", "error", err)
		return nil, 0, err
	}
	return groups, total, nil
}

func (uc *AdminGroupUsecase) Update(ctx context.Context, group *AdminGroup) (*AdminGroup, error) {
	currentGroup, err := uc.groupRepo.FindByID(ctx, group.ID)
	if data.IsNotFound(err) {
		return nil, errors.ErrorAdminGroupNotFound
	}
	if err != nil {
		uc.logger.Error("failed to get group", "error", err)
		return nil, err
	}

	// Skip existence check if name unchanged (allow self-update)
	if currentGroup.Name != group.Name {
		exists, err := uc.groupRepo.ExistsByName(ctx, group.Name)
		if err != nil {
			uc.logger.Error("failed to check if group name exists", "error", err)
			return nil, err
		}
		if exists {
			return nil, errors.ErrorAdminGroupAlreadyExists
		}
	}

	currentGroup.Name = group.Name
	updatedGroup, err := uc.groupRepo.Update(ctx, currentGroup)
	if err != nil {
		uc.logger.Error("failed to update group", "error", err)
		return nil, err
	}
	return updatedGroup, nil
}

func (uc *AdminGroupUsecase) Delete(ctx context.Context, id string) error {
	_, err := uc.groupRepo.FindByID(ctx, id)
	if data.IsNotFound(err) {
		return errors.ErrorAdminGroupNotFound
	}
	if err != nil {
		uc.logger.Error("failed to get group", "error", err)
		return err
	}
	err = uc.groupRepo.Delete(ctx, id)
	if err != nil {
		uc.logger.Error("failed to delete group", "error", err)
		return err
	}
	err = uc.gmRepo.DeleteByGroupID(ctx, id)
	if err != nil {
		uc.logger.Error("failed to delete group member", "error", err)
		return err
	}

	return nil
}
