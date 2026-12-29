package providermodel

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	dify_predicate "github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/providermodel"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
	"github.com/pkg/errors"
)

// Repo provides data access for provider models in dify database.
type Repo interface {
	data.TransactionalRepository[Repo]
	Get(ctx context.Context, selector *dify.ProviderModelSelector) (*dify.ProviderModel, error)
	List(ctx context.Context, selector *dify.ProviderModelSelector, offset int, limit int) ([]*dify.ProviderModel, error)
	ListWithoutPagination(ctx context.Context, selector *dify.ProviderModelSelector) ([]*dify.ProviderModel, error)
	Count(ctx context.Context, selector *dify.ProviderModelSelector) (int, error)
	Exists(ctx context.Context, selector *dify.ProviderModelSelector) (bool, error)
	Create(ctx context.Context, fields *dify.ProviderModelFields) (*dify.ProviderModel, error)
	Update(ctx context.Context, selector *dify.ProviderModelSelector, fields *dify.ProviderModelFields) error
	Delete(ctx context.Context, selector *dify.ProviderModelSelector) error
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

func (r *repo) Get(ctx context.Context, selector *dify.ProviderModelSelector) (*dify.ProviderModel, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	p, err := r.client().ProviderModel.Query().Where(predicates...).First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, pcerrors.ErrProviderModelNotFound
		}
		return nil, errors.Wrap(err, "failed to get provider model")
	}
	return convertEntToBiz(p), nil
}

func (r *repo) List(ctx context.Context, selector *dify.ProviderModelSelector, offset int, limit int) ([]*dify.ProviderModel, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	query := r.client().ProviderModel.Query().
		Where(predicates...).
		Order(dify_ent.Desc(providermodel.FieldCreatedAt)).
		Offset(offset)
	if limit > 0 {
		query = query.Limit(limit)
	}
	models, err := query.All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list provider models")
	}
	return convertEntsToBiz(models), nil
}

func (r *repo) ListWithoutPagination(ctx context.Context, selector *dify.ProviderModelSelector) ([]*dify.ProviderModel, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	models, err := r.client().ProviderModel.Query().Where(predicates...).All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list provider models")
	}
	return convertEntsToBiz(models), nil
}

func (r *repo) Count(ctx context.Context, selector *dify.ProviderModelSelector) (int, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return 0, err
	}
	return r.client().ProviderModel.Query().Where(predicates...).Count(ctx)
}

func (r *repo) Exists(ctx context.Context, selector *dify.ProviderModelSelector) (bool, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return false, err
	}
	return r.client().ProviderModel.Query().Where(predicates...).Exist(ctx)
}

func (r *repo) Create(ctx context.Context, fields *dify.ProviderModelFields) (*dify.ProviderModel, error) {
	now := time.Now().UTC()
	builder := r.client().ProviderModel.Create().SetCreatedAt(now).SetUpdatedAt(now)
	if err := applyFields(builder, fields); err != nil {
		return nil, err
	}
	p, err := builder.Save(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create provider model")
	}
	return convertEntToBiz(p), nil
}

func (r *repo) Update(ctx context.Context, selector *dify.ProviderModelSelector, fields *dify.ProviderModelFields) error {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return err
	}
	builder := r.client().ProviderModel.Update().Where(predicates...).SetUpdatedAt(time.Now().UTC())
	if err := applyUpdateFields(builder, fields); err != nil {
		return err
	}
	_, err = builder.Save(ctx)
	return errors.Wrap(err, "failed to update provider model")
}

func (r *repo) Delete(ctx context.Context, selector *dify.ProviderModelSelector) error {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return err
	}
	_, err = r.client().ProviderModel.Delete().Where(predicates...).Exec(ctx)
	return errors.Wrap(err, "failed to delete provider model")
}

func (r *repo) buildSelector(selector *dify.ProviderModelSelector) ([]dify_predicate.ProviderModel, error) {
	predicates := make([]dify_predicate.ProviderModel, 0, 10)
	if selector == nil {
		return predicates, nil
	}
	if selector.ID != nil && *selector.ID != "" {
		uid, err := uuid.Parse(*selector.ID)
		if err != nil {
			return nil, pcerrors.ErrInvalidID
		}
		predicates = append(predicates, providermodel.ID(uid))
	}
	if len(selector.IDIn) > 0 {
		ids := make([]uuid.UUID, len(selector.IDIn))
		for i, id := range selector.IDIn {
			uid, err := uuid.Parse(id)
			if err != nil {
				return nil, pcerrors.ErrInvalidID
			}
			ids[i] = uid
		}
		predicates = append(predicates, providermodel.IDIn(ids...))
	}
	if selector.IDNotEQ != nil && *selector.IDNotEQ != "" {
		uid, err := uuid.Parse(*selector.IDNotEQ)
		if err != nil {
			return nil, pcerrors.ErrInvalidID
		}
		predicates = append(predicates, providermodel.IDNEQ(uid))
	}
	if selector.TenantID != nil && *selector.TenantID != "" {
		predicates = append(predicates, providermodel.TenantID(*selector.TenantID))
	}
	if len(selector.TenantIDIn) > 0 {
		predicates = append(predicates, providermodel.TenantIDIn(selector.TenantIDIn...))
	}
	if len(selector.TenantIDNotIn) > 0 {
		predicates = append(predicates, providermodel.TenantIDNotIn(selector.TenantIDNotIn...))
	}
	if selector.ProviderName != nil && *selector.ProviderName != "" {
		predicates = append(predicates, providermodel.ProviderName(*selector.ProviderName))
	}
	if len(selector.ProviderNameIn) > 0 {
		predicates = append(predicates, providermodel.ProviderNameIn(selector.ProviderNameIn...))
	}
	if selector.ProviderNameContains != nil && *selector.ProviderNameContains != "" {
		predicates = append(predicates, providermodel.ProviderNameContains(*selector.ProviderNameContains))
	}
	if selector.ModelName != nil && *selector.ModelName != "" {
		predicates = append(predicates, providermodel.ModelName(*selector.ModelName))
	}
	if len(selector.ModelNameIn) > 0 {
		predicates = append(predicates, providermodel.ModelNameIn(selector.ModelNameIn...))
	}
	if selector.ModelNameContains != nil && *selector.ModelNameContains != "" {
		predicates = append(predicates, providermodel.ModelNameContains(*selector.ModelNameContains))
	}
	if selector.ModelType != nil && *selector.ModelType != "" {
		predicates = append(predicates, providermodel.ModelType(*selector.ModelType))
	}
	if len(selector.ModelTypeIn) > 0 {
		predicates = append(predicates, providermodel.ModelTypeIn(selector.ModelTypeIn...))
	}
	if selector.ModelTypeContains != nil && *selector.ModelTypeContains != "" {
		predicates = append(predicates, providermodel.ModelTypeContains(*selector.ModelTypeContains))
	}
	if selector.CredentialID != nil && *selector.CredentialID != "" {
		predicates = append(predicates, providermodel.CredentialID(*selector.CredentialID))
	}
	if len(selector.CredentialIDIn) > 0 {
		predicates = append(predicates, providermodel.CredentialIDIn(selector.CredentialIDIn...))
	}
	if len(selector.CredentialIDNotIn) > 0 {
		predicates = append(predicates, providermodel.CredentialIDNotIn(selector.CredentialIDNotIn...))
	}
	return predicates, nil
}

func applyFields(builder *dify_ent.ProviderModelCreate, fields *dify.ProviderModelFields) error {
	if fields.TenantID != nil {
		builder.SetTenantID(*fields.TenantID)
	}
	if fields.ProviderName != nil {
		builder.SetProviderName(*fields.ProviderName)
	}
	if fields.ModelName != nil {
		builder.SetModelName(*fields.ModelName)
	}
	if fields.ModelType != nil {
		builder.SetModelType(*fields.ModelType)
	}
	if fields.IsValid != nil {
		builder.SetIsValid(*fields.IsValid)
	}
	if fields.CredentialID != nil {
		builder.SetCredentialID(*fields.CredentialID)
	}
	return nil
}

func applyUpdateFields(builder *dify_ent.ProviderModelUpdate, fields *dify.ProviderModelFields) error {
	if fields.TenantID != nil {
		builder.SetTenantID(*fields.TenantID)
	}
	if fields.ProviderName != nil {
		builder.SetProviderName(*fields.ProviderName)
	}
	if fields.ModelName != nil {
		builder.SetModelName(*fields.ModelName)
	}
	if fields.ModelType != nil {
		builder.SetModelType(*fields.ModelType)
	}
	if fields.IsValid != nil {
		builder.SetIsValid(*fields.IsValid)
	}
	if fields.CredentialID != nil {
		builder.SetCredentialID(*fields.CredentialID)
	}
	return nil
}

func convertEntToBiz(p *dify_ent.ProviderModel) *dify.ProviderModel {
	return &dify.ProviderModel{
		ID:           p.ID.String(),
		TenantID:     p.TenantID,
		ProviderName: p.ProviderName,
		ModelName:    p.ModelName,
		ModelType:    p.ModelType,
		IsValid:      p.IsValid,
		CredentialID: p.CredentialID,
		CreatedAt:    p.CreatedAt,
		UpdatedAt:    p.UpdatedAt,
	}
}

func convertEntsToBiz(models []*dify_ent.ProviderModel) []*dify.ProviderModel {
	res := make([]*dify.ProviderModel, 0, len(models))
	for _, p := range models {
		res = append(res, convertEntToBiz(p))
	}
	return res
}
