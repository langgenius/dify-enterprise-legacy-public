package service

import (
	"context"
	"log/slog"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	commonpb "github.com/langgenius/dify-enterprise/pkg/apis/pagination"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type SecretKeyService struct {
	v1.UnimplementedAdminSecretKeyServer
	uc     *biz.SecretKeyUsecase
	logger *slog.Logger
}

func NewSecretKeyService(uc *biz.SecretKeyUsecase, logger *slog.Logger) *SecretKeyService {
	return &SecretKeyService{
		uc:     uc,
		logger: logger.With("component", "service/secretkey", "usecase", "secretkey"),
	}
}

func (s *SecretKeyService) CreateSecretKey(ctx context.Context, req *v1.CreateSecretKeyReq) (*v1.CreateSecretKeyReply, error) {
	if req.Name == "" {
		s.logger.Warn("attempted to create secret key with empty name")
		return nil, errors.ErrorSecretKeyNameEmpty
	}
	adminApi, err := s.uc.Create(ctx, req.Name)
	if err != nil {
		s.logger.Error("failed to create secret key", "error", err)
		return nil, err
	}

	return &v1.CreateSecretKeyReply{
		Id:         adminApi.ID,
		Name:       adminApi.Name,
		SecretKey:  adminApi.SecretKey,
		CreatedAt:  timestamppb.New(adminApi.CreatedAt),
		LastActive: timestamppb.New(adminApi.LastActiveAt),
	}, nil
}

func (s *SecretKeyService) DeleteSecretKey(ctx context.Context, req *v1.DeleteSecretKeyReq) (*v1.DeleteSecretKeyReply, error) {
	if req.Id == "" {
		s.logger.Warn("attempted to delete secret key with empty ID")
		return nil, errors.ErrorMissingRequiredParameter
	}
	ok, err := s.uc.Delete(ctx, req.Id)
	if err != nil {
		s.logger.Error("failed to delete secret key", "id", req.Id, "error", err)
		return nil, err
	}
	if !ok {
		s.logger.Error("failed to delete secret key: operation returned false", "id", req.Id)
		return nil, errors.ErrorSecretKeyDeleteFailed
	}
	s.logger.Info("secret key deleted successfully", "id", req.Id)
	return &v1.DeleteSecretKeyReply{
		Message: "Secret key deleted successfully",
	}, nil
}

func (s *SecretKeyService) ListSecretKeys(ctx context.Context, req *v1.ListSecretKeysReq) (*v1.ListSecretKeysReply, error) {
	s.logger.Info("listing secret keys",
		"page", req.PageNumber, "per_page", req.ResultsPerPage, "reverse", req.Reverse)

	secretKeyList, pagination, err := s.uc.ListAll(ctx, biz.NewListOption(
		pagination.PageOption{
			PageNumber:    req.PageNumber,
			ResultPerPage: req.ResultsPerPage,
			Reverse:       req.Reverse,
		},
		nil,
	))

	if err != nil {
		s.logger.Error("failed to list secret keys", "error", err)
		return nil, err
	}

	data := []*v1.SecretKey{}

	for _, v := range secretKeyList.Items {
		data = append(data, &v1.SecretKey{
			Id:              v.ID,
			Name:            v.Name,
			SecretKeyMasked: v.MaskedSecretKey,
			CreatedAt:       timestamppb.New(v.CreatedAt),
			LastActive:      timestamppb.New(v.LastActiveAt),
		})
	}

	return &v1.ListSecretKeysReply{
		Data: data,
		Pagination: &commonpb.Pagination{
			TotalCount:  pagination.TotalCount,
			PerPage:     pagination.PerPage,
			CurrentPage: pagination.CurrentPage,
			TotalPages:  pagination.TotalPages,
		},
	}, nil
}
