package biz

import (
	"context"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
)

type AdminGroupMemberRepo interface {
	List(ctx context.Context, op ListOption) ([]AdminGroupMember, int, error)
	Exists(ctx context.Context, groupID string) (bool, error)
	FindByGroupID(ctx context.Context, groupID string) ([]*AdminGroupMember, error)
	FindByGroupIDAndMemberID(ctx context.Context, groupID string, memberID string) (*AdminGroupMember, error)
	Add(ctx context.Context, groupID string, memberID string) (AdminGroupMember, error)
	AddBatch(ctx context.Context, groupID string, memberIDs []string) ([]AdminGroupMember, error)
	Delete(ctx context.Context, groupID string, memberID string) error
	DeleteByMemberID(ctx context.Context, memberID string) error
	DeleteByGroupID(ctx context.Context, groupID string) error
}

type AdminGroupMember struct {
	GroupID  string
	MemberID string
}

type AdminGroupMemberUsecase struct {
	groupRepo       AdminGroupRepo
	memberRepo      AdminMemberRepo
	groupMemberRepo AdminGroupMemberRepo
	logger          *slog.Logger
}

func NewAdminGroupMemberUsecase(repo AdminGroupMemberRepo, grepo AdminGroupRepo, mrepo AdminMemberRepo, logger *slog.Logger) *AdminGroupMemberUsecase {
	return &AdminGroupMemberUsecase{
		groupMemberRepo: repo,
		groupRepo:       grepo,
		memberRepo:      mrepo,
		logger:          logger,
	}
}

func (uc *AdminGroupMemberUsecase) List(ctx context.Context, op ListOption) ([]AdminGroupMember, int, error) {
	selector := op.Selector
	if selector.GroupID == "" {
		return nil, 0, errors.ErrorInvalidArgument
	}
	_, err := uc.groupRepo.FindByID(ctx, selector.GroupID)
	if data.IsNotFound(err) {
		return nil, 0, nil
	}
	if err != nil {
		uc.logger.Error("failed to check if group exists", "error", err)
		return nil, 0, err
	}
	members, count, err := uc.groupMemberRepo.List(ctx, op)
	if err != nil {
		uc.logger.Error("failed to list group members", "error", err)
		return nil, 0, err
	}

	return members, count, nil
}

func (uc *AdminGroupMemberUsecase) Add(ctx context.Context, gid string, mid string) (AdminGroupMember, error) {
	_, err := uc.groupRepo.FindByID(ctx, gid)
	if data.IsNotFound(err) {
		return AdminGroupMember{}, errors.ErrorAdminGroupNotFound
	}
	if err != nil {
		uc.logger.Error("failed to check if group exists", "error", err)
		return AdminGroupMember{}, err
	}

	_, err = uc.memberRepo.FindByID(ctx, mid)
	switch {
	case data.IsNotFound(err):
		return AdminGroupMember{}, errors.ErrorMemberNotFound
	case err != nil:
		uc.logger.Error("failed to find member", "error", err)
		return AdminGroupMember{}, err
	}

	// Idempotent: return existing member if already in group
	existingMember, err := uc.groupMemberRepo.FindByGroupIDAndMemberID(ctx, gid, mid)
	if err == nil {
		return *existingMember, nil
	}
	if !data.IsNotFound(err) {
		uc.logger.Error("failed to check if member exists in group", "error", err)
		return AdminGroupMember{}, err
	}

	gm, err := uc.groupMemberRepo.Add(ctx, gid, mid)
	if err != nil {
		uc.logger.Error("failed to add group member", "error", err)
		return AdminGroupMember{}, err
	}
	return gm, nil
}

func (uc *AdminGroupMemberUsecase) Delete(ctx context.Context, gid, mid string) error {
	_, err := uc.groupRepo.FindByID(ctx, gid)
	if data.IsNotFound(err) {
		return errors.ErrorAdminGroupNotFound
	}
	if err != nil {
		uc.logger.Error("failed to check if group exists", "error", err)
		return err
	}

	_, err = uc.groupMemberRepo.FindByGroupIDAndMemberID(ctx, gid, mid)
	if data.IsNotFound(err) {
		return errors.ErrorMemberNotFound
	}
	if err != nil {
		uc.logger.Error("failed to check if member exists in group", "error", err)
		return err
	}

	return uc.groupMemberRepo.Delete(ctx, gid, mid)
}
