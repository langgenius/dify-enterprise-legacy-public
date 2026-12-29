package appmodelconfig

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyappmodelconfig"
	dify_predicate "github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
	"github.com/pkg/errors"
)

// Repo provides data access for app model configs in dify database.
type Repo interface {
	data.TransactionalRepository[Repo]
	Get(ctx context.Context, selector *dify.AppModelConfigSelector) (*dify.AppModelConfig, error)
	List(ctx context.Context, selector *dify.AppModelConfigSelector, offset int, limit int) ([]*dify.AppModelConfig, error)
	ListWithoutPagination(ctx context.Context, selector *dify.AppModelConfigSelector) ([]*dify.AppModelConfig, error)
}

type repo struct {
	difyClient *dify_ent.Client
	tx         *dify_ent.Tx
	logger     *slog.Logger
}

func NewRepo(difyClient data.DifyClient, logger *slog.Logger) Repo {
	return &repo{difyClient: difyClient, logger: logger}
}

func (r *repo) client() *dify_ent.Client {
	if r.tx != nil {
		return r.tx.Client()
	}
	return r.difyClient
}

func (r *repo) Begin(ctx context.Context) (data.TransactionalRepository[Repo], error) {
	tx, err := r.difyClient.Tx(ctx)
	if err != nil {
		return nil, err
	}
	return &repo{difyClient: r.difyClient, tx: tx, logger: r.logger}, nil
}

func (r *repo) GetTx() data.Transaction { return r.tx }
func (r *repo) Unwrap() Repo            { return r }

func (r *repo) Get(ctx context.Context, selector *dify.AppModelConfigSelector) (*dify.AppModelConfig, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	config, err := r.client().DifyAppModelConfig.Query().Where(predicates...).First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, pcerrors.ErrDifyAppModelConfigNotFound
		}
		return nil, errors.Wrap(err, "failed to get app model config")
	}
	return r.convertToBiz(ctx, config)
}

func (r *repo) List(ctx context.Context, selector *dify.AppModelConfigSelector, offset int, limit int) ([]*dify.AppModelConfig, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	query := r.client().DifyAppModelConfig.Query().Where(predicates...).Offset(offset)
	if limit > 0 {
		query = query.Limit(limit)
	}
	configs, err := query.All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list app model configs")
	}
	return r.convertToBizList(ctx, configs)
}

func (r *repo) ListWithoutPagination(ctx context.Context, selector *dify.AppModelConfigSelector) ([]*dify.AppModelConfig, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	configs, err := r.client().DifyAppModelConfig.Query().Where(predicates...).All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list app model configs")
	}
	return r.convertToBizList(ctx, configs)
}

func (r *repo) buildSelector(selector *dify.AppModelConfigSelector) ([]dify_predicate.DifyAppModelConfig, error) {
	predicates := make([]dify_predicate.DifyAppModelConfig, 0, 10)
	if selector == nil {
		return predicates, nil
	}
	if selector.ID != "" {
		predicates = append(predicates, difyappmodelconfig.ID(selector.ID))
	}
	if len(selector.IDIn) > 0 {
		predicates = append(predicates, difyappmodelconfig.IDIn(selector.IDIn...))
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

func (r *repo) convertToBiz(ctx context.Context, config *dify_ent.DifyAppModelConfig) (*dify.AppModelConfig, error) {
	app, err := r.client().DifyApp.Query().
		Where(difyapp.ID(uuid.MustParse(config.AppID))).
		First(ctx)
	if err != nil {
		r.logger.Error("failed to get app for model config", "error", err, "config_id", config.ID, "app_id", config.AppID)
		return nil, errors.Wrap(err, "failed to get app for model config")
	}
	return &dify.AppModelConfig{
		ID:                config.ID,
		AppID:             config.AppID,
		Provider:          config.Provider,
		Model:             config.Model,
		Configs:           config.Configs,
		AgentMode:         config.AgentMode,
		AppIcon:           app.Icon,
		AppName:           app.Name,
		AppIconBackground: app.IconBackground,
		CreatedAt:         config.CreatedAt,
		UpdatedAt:         config.UpdatedAt,
	}, nil
}

func (r *repo) convertToBizList(ctx context.Context, configs []*dify_ent.DifyAppModelConfig) ([]*dify.AppModelConfig, error) {
	result := make([]*dify.AppModelConfig, 0, len(configs))
	for _, config := range configs {
		c, err := r.convertToBiz(ctx, config)
		if err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, nil
}
