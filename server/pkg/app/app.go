package app

import (
	"context"
	"log/slog"

	"github.com/google/wire"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
)

func NewClient(c common.DataSource) (data.DifyClient, func(), error) {
	source, err := c.GetSource()
	if err != nil {
		return nil, nil, err
	}
	ret, err := ent.Open(string(c.GetDriver()), source)
	if err != nil {
		return nil, nil, err
	}
	return ret, func() {
	}, nil
}

var ProviderSet = wire.NewSet(
	NewDifyAppRepo,
	NewDifyAppCommonUsecase,
	NewSearchRepo,
	NewCommonUsecase,
)

type DifyAppCommonUsecase interface {
	ListPublishedWorkflow(ctx context.Context, tenantID string) ([]*DifyApp, error)
	ListPublishedAgent(ctx context.Context, tenantID string) ([]*DifyApp, error)
	ListNormalByIDs(ctx context.Context, ids []string, modeFilter, nameFilter string) ([]*DifyApp, error)
}

type difyAppCommonUsecase struct {
	repo   DifyAppRepo
	logger *slog.Logger
}

func NewDifyAppCommonUsecase(repo DifyAppRepo, logger *slog.Logger) DifyAppCommonUsecase {
	return &difyAppCommonUsecase{repo: repo, logger: logger}
}

func (uc *difyAppCommonUsecase) ListPublishedWorkflow(ctx context.Context, tenantID string) ([]*DifyApp, error) {
	return uc.repo.ListPublishedWorkflow(ctx, tenantID)
}

func (uc *difyAppCommonUsecase) ListPublishedAgent(ctx context.Context, tenantID string) ([]*DifyApp, error) {
	return uc.repo.ListPublishedAgent(ctx, tenantID)
}

func (uc *difyAppCommonUsecase) ListNormalByIDs(ctx context.Context, ids []string, modeFilter, nameFilter string) ([]*DifyApp, error) {
	return uc.repo.ListNormalByIDs(ctx, ids, modeFilter, nameFilter)
}
