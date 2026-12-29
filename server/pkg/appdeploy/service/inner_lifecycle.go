package service

import (
	"context"
	stderrors "errors"

	"github.com/go-kratos/kratos/v3/errors"
	"google.golang.org/protobuf/types/known/emptypb"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

type InnerLifecycleService struct {
	v1.UnimplementedInnerLifecycleServiceServer

	guard   *biz.DeletionGuardUsecase
	cleanup *biz.DeletionCleanupUsecase
}

var _ v1.InnerLifecycleServiceServer = (*InnerLifecycleService)(nil)

func NewInnerLifecycleService(guard *biz.DeletionGuardUsecase, cleanup *biz.DeletionCleanupUsecase) *InnerLifecycleService {
	return &InnerLifecycleService{guard: guard, cleanup: cleanup}
}

func (s *InnerLifecycleService) CheckAppDeletable(ctx context.Context, req *v1.CheckAppDeletableRequest) (*v1.CheckAppDeletableResponse, error) {
	appID, err := parseUUID(req.GetAppId(), v1.ErrorReason_APPDEPLOY_INVALID_APP_ID.String())
	if err != nil {
		return nil, err
	}
	_, err = s.guard.CheckAppDeletable(ctx, appID)
	switch {
	case err == nil:
		return &v1.CheckAppDeletableResponse{Deletable: true}, nil
	case stderrors.Is(err, biz.ErrAppHasActiveDeployments):
		return &v1.CheckAppDeletableResponse{
			Deletable: false,
			Reason:    "app has active deployments",
		}, nil
	default:
		return nil, mapError(err)
	}
}

func (s *InnerLifecycleService) CheckSourceVersionDeletable(ctx context.Context, req *v1.CheckSourceVersionDeletableRequest) (*v1.CheckSourceVersionDeletableResponse, error) {
	appID, err := parseUUID(req.GetAppId(), v1.ErrorReason_APPDEPLOY_INVALID_APP_ID.String())
	if err != nil {
		return nil, err
	}
	sourceVersionID, err := parseUUID(req.GetSourceVersionId(), v1.ErrorReason_APPDEPLOY_INVALID_SOURCE_VERSION_ID.String())
	if err != nil {
		return nil, err
	}
	switch err := s.guard.CheckSourceVersionDeletable(ctx, appID, sourceVersionID); {
	case err == nil:
		return &v1.CheckSourceVersionDeletableResponse{Deletable: true}, nil
	case stderrors.Is(err, biz.ErrSourceVersionInUse):
		return &v1.CheckSourceVersionDeletableResponse{
			Deletable: false,
			Reason:    "source version is in use by an active deployment",
		}, nil
	default:
		return nil, mapError(err)
	}
}

func (s *InnerLifecycleService) PrepareAppDeletion(ctx context.Context, req *v1.PrepareAppDeletionRequest) (*emptypb.Empty, error) {
	tenantID, err := parseUUID(req.GetTenantId(), v1.ErrorReason_APPDEPLOY_INVALID_TENANT_ID.String())
	if err != nil {
		return nil, err
	}
	appID, err := parseUUID(req.GetAppId(), v1.ErrorReason_APPDEPLOY_INVALID_APP_ID.String())
	if err != nil {
		return nil, err
	}
	prepared, err := s.cleanup.PrepareAppDeletion(ctx, tenantID, appID)
	if err != nil {
		return nil, mapError(err)
	}
	if !prepared {
		return nil, errors.Conflict(v1.ErrorReason_APPDEPLOY_APP_HAS_ACTIVE_DEPLOYMENTS.String(), "app has active deployments")
	}
	return &emptypb.Empty{}, nil
}
