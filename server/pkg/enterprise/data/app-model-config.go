package data

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyappmodelconfig"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type difyAppModelConfigRepo struct {
	data   *Data
	logger *slog.Logger
}

func NewDifyAppModelConfigRepo(data *Data, logger *slog.Logger) biz.DifyAppModelConfigRepo {
	return &difyAppModelConfigRepo{
		data:   data,
		logger: logger,
	}
}

func (r *difyAppModelConfigRepo) buildSelector(ctx context.Context, selector *biz.DifyAppModelConfigSelector) ([]predicate.DifyAppModelConfig, error) {
	predicates := make([]predicate.DifyAppModelConfig, 0)
	if selector.ID != "" {
		predicates = append(predicates, difyappmodelconfig.ID(selector.ID))
	}
	if selector.AppID != "" {
		predicates = append(predicates, difyappmodelconfig.AppID(selector.AppID))
	}
	if selector.Provider != "" {
		predicates = append(predicates, difyappmodelconfig.Provider(selector.Provider))
	}
	if selector.Model != "" {
		predicates = append(predicates, difyappmodelconfig.Model(selector.Model))
	}
	if selector.Configs != "" {
		predicates = append(predicates, difyappmodelconfig.Configs(selector.Configs))
	}
	if selector.AgentMode != "" {
		predicates = append(predicates, difyappmodelconfig.AgentMode(selector.AgentMode))
	}
	if selector.AgentModeContains != "" {
		predicates = append(predicates, difyappmodelconfig.AgentModeContains(selector.AgentModeContains))
	}
	return predicates, nil
}

func (r *difyAppModelConfigRepo) Get(ctx context.Context, selector *biz.DifyAppModelConfigSelector) (*biz.DifyAppModelConfig, error) {
	predicates, err := r.buildSelector(ctx, selector)
	if err != nil {
		return nil, err
	}
	appModelConfig, err := r.data.difyClient.DifyAppModelConfig.Query().Where(predicates...).First(ctx)
	if err != nil {
		return nil, err
	}
	return r.convertDifyAppModelConfigToBiz(ctx, appModelConfig)
}

func (r *difyAppModelConfigRepo) List(ctx context.Context, selector *biz.DifyAppModelConfigSelector, offset int, limit int) ([]*biz.DifyAppModelConfig, error) {
	predicates, err := r.buildSelector(ctx, selector)
	if err != nil {
		return nil, err
	}
	appModelConfigs, err := r.data.difyClient.DifyAppModelConfig.Query().Where(predicates...).Offset(offset).Limit(limit).All(ctx)
	if err != nil {
		return nil, err
	}
	return r.convertDifyAppModelConfigsToBiz(ctx, appModelConfigs)
}

func (r *difyAppModelConfigRepo) ListWithoutPagination(ctx context.Context, selector *biz.DifyAppModelConfigSelector) ([]*biz.DifyAppModelConfig, error) {
	predicates, err := r.buildSelector(ctx, selector)
	if err != nil {
		return nil, err
	}
	appModelConfigs, err := r.data.difyClient.DifyAppModelConfig.Query().Where(predicates...).All(ctx)
	if err != nil {
		return nil, err
	}
	return r.convertDifyAppModelConfigsToBiz(ctx, appModelConfigs)
}

func (r *difyAppModelConfigRepo) convertDifyAppModelConfigToBiz(ctx context.Context, appModelConfig *dify_ent.DifyAppModelConfig) (*biz.DifyAppModelConfig, error) {
	app, err := r.data.difyClient.DifyApp.Query().Where(difyapp.ID(uuid.MustParse(appModelConfig.AppID))).First(ctx)
	if err != nil {
		r.logger.Error("failed to get app", "error", err)
		return nil, err
	}
	return &biz.DifyAppModelConfig{
		ID:                appModelConfig.ID,
		AppID:             appModelConfig.AppID,
		Provider:          appModelConfig.Provider,
		Model:             appModelConfig.Model,
		Configs:           appModelConfig.Configs,
		AgentMode:         appModelConfig.AgentMode,
		AppIcon:           app.Icon,
		AppName:           app.Name,
		AppIconBackground: app.IconBackground,
		CreatedAt:         appModelConfig.CreatedAt,
		UpdatedAt:         appModelConfig.UpdatedAt,
	}, nil
}

func (r *difyAppModelConfigRepo) convertDifyAppModelConfigsToBiz(ctx context.Context, appModelConfigs []*dify_ent.DifyAppModelConfig) ([]*biz.DifyAppModelConfig, error) {
	res := make([]*biz.DifyAppModelConfig, 0)
	for _, appModelConfig := range appModelConfigs {
		appModelConfig, err := r.convertDifyAppModelConfigToBiz(ctx, appModelConfig)
		if err != nil {
			r.logger.Error("failed to convert dify app model config to biz", "error", err)
			return nil, err
		}
		res = append(res, appModelConfig)
	}
	return res, nil
}
