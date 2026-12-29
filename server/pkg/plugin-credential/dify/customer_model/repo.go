package customermodel

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	dify_predicate "github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/providermodelcredential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
	"github.com/pkg/errors"
)

// Repo provides data access for customer model credentials in dify database.
type Repo interface {
	data.TransactionalRepository[Repo]
	Get(ctx context.Context, selector *dify.ProviderModelCredentialSelector) (*dify.ProviderModelCredential, error)
	List(ctx context.Context, selector *dify.ProviderModelCredentialSelector, offset int, limit int) ([]*dify.ProviderModelCredential, error)
	ListWithoutPagination(ctx context.Context, selector *dify.ProviderModelCredentialSelector) ([]*dify.ProviderModelCredential, error)
	Count(ctx context.Context, selector *dify.ProviderModelCredentialSelector) (int, error)
	Exists(ctx context.Context, selector *dify.ProviderModelCredentialSelector) (bool, error)
	Create(ctx context.Context, fields *dify.ProviderModelCredentialFields) (*dify.ProviderModelCredential, error)
	Update(ctx context.Context, selector *dify.ProviderModelCredentialSelector, fields *dify.ProviderModelCredentialFields) error
	Delete(ctx context.Context, selector *dify.ProviderModelCredentialSelector) error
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

func (r *repo) Get(ctx context.Context, selector *dify.ProviderModelCredentialSelector) (*dify.ProviderModelCredential, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	p, err := r.client().ProviderModelCredential.Query().Where(predicates...).First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, pcerrors.ErrProviderModelCredentialNotFound
		}
		return nil, errors.Wrap(err, "failed to get provider model credential")
	}
	return convertEntToBiz(p), nil
}

func (r *repo) List(ctx context.Context, selector *dify.ProviderModelCredentialSelector, offset int, limit int) ([]*dify.ProviderModelCredential, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	query := r.client().ProviderModelCredential.Query().
		Where(predicates...).
		Order(dify_ent.Desc(providermodelcredential.FieldCreatedAt)).
		Offset(offset)
	if limit > 0 {
		query = query.Limit(limit)
	}
	credentials, err := query.All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list provider model credentials")
	}
	return convertEntsToBiz(credentials), nil
}

func (r *repo) ListWithoutPagination(ctx context.Context, selector *dify.ProviderModelCredentialSelector) ([]*dify.ProviderModelCredential, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	credentials, err := r.client().ProviderModelCredential.Query().Where(predicates...).All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list provider model credentials")
	}
	return convertEntsToBiz(credentials), nil
}

func (r *repo) Count(ctx context.Context, selector *dify.ProviderModelCredentialSelector) (int, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return 0, err
	}
	return r.client().ProviderModelCredential.Query().Where(predicates...).Count(ctx)
}

func (r *repo) Exists(ctx context.Context, selector *dify.ProviderModelCredentialSelector) (bool, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return false, err
	}
	return r.client().ProviderModelCredential.Query().Where(predicates...).Exist(ctx)
}

func (r *repo) Create(ctx context.Context, fields *dify.ProviderModelCredentialFields) (*dify.ProviderModelCredential, error) {
	now := time.Now().UTC()
	builder := r.client().ProviderModelCredential.Create().SetCreatedAt(now).SetUpdatedAt(now)
	if fields.ID != "" {
		id, err := uuid.Parse(fields.ID)
		if err != nil {
			return nil, err
		}
		builder.SetID(id)
	}
	if err := applyFields(builder, fields); err != nil {
		return nil, err
	}
	p, err := builder.Save(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create provider model credential")
	}
	return convertEntToBiz(p), nil
}

func (r *repo) Update(ctx context.Context, selector *dify.ProviderModelCredentialSelector, fields *dify.ProviderModelCredentialFields) error {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return err
	}
	builder := r.client().ProviderModelCredential.Update().Where(predicates...).SetUpdatedAt(time.Now().UTC())
	if err := applyUpdateFields(builder, fields); err != nil {
		return err
	}
	changed, err := builder.Save(ctx)
	if err == nil && changed == 0 && selector.ID != nil && selector.TenantID != nil {
		return errors.New("workspace credential projection not found")
	}
	return errors.Wrap(err, "failed to update provider model credential")
}

func (r *repo) Delete(ctx context.Context, selector *dify.ProviderModelCredentialSelector) error {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return err
	}
	_, err = r.client().ProviderModelCredential.Delete().Where(predicates...).Exec(ctx)
	return errors.Wrap(err, "failed to delete provider model credential")
}

func (r *repo) buildSelector(selector *dify.ProviderModelCredentialSelector) ([]dify_predicate.ProviderModelCredential, error) {
	predicates := make([]dify_predicate.ProviderModelCredential, 0, 10)
	if selector == nil {
		return predicates, nil
	}
	if selector.ID != nil && *selector.ID != "" {
		uid, err := uuid.Parse(*selector.ID)
		if err != nil {
			return nil, pcerrors.ErrInvalidID
		}
		predicates = append(predicates, providermodelcredential.ID(uid))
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
		predicates = append(predicates, providermodelcredential.IDIn(ids...))
	}
	if selector.IDNotEQ != nil && *selector.IDNotEQ != "" {
		uid, err := uuid.Parse(*selector.IDNotEQ)
		if err != nil {
			return nil, pcerrors.ErrInvalidID
		}
		predicates = append(predicates, providermodelcredential.IDNEQ(uid))
	}
	if len(selector.IDNotIn) > 0 {
		ids := make([]uuid.UUID, len(selector.IDNotIn))
		for i, id := range selector.IDNotIn {
			uid, err := uuid.Parse(id)
			if err != nil {
				return nil, pcerrors.ErrInvalidID
			}
			ids[i] = uid
		}
		predicates = append(predicates, providermodelcredential.IDNotIn(ids...))
	}
	if selector.TenantID != nil && *selector.TenantID != "" {
		predicates = append(predicates, providermodelcredential.TenantID(*selector.TenantID))
	}
	if len(selector.TenantIDIn) > 0 {
		predicates = append(predicates, providermodelcredential.TenantIDIn(selector.TenantIDIn...))
	}
	if len(selector.TenantIDNotIn) > 0 {
		predicates = append(predicates, providermodelcredential.TenantIDNotIn(selector.TenantIDNotIn...))
	}
	if selector.ProviderName != nil && *selector.ProviderName != "" {
		predicates = append(predicates, providermodelcredential.ProviderName(*selector.ProviderName))
	}
	if len(selector.ProviderNameIn) > 0 {
		predicates = append(predicates, providermodelcredential.ProviderNameIn(selector.ProviderNameIn...))
	}
	if len(selector.ProviderNameNotIn) > 0 {
		predicates = append(predicates, providermodelcredential.ProviderNameNotIn(selector.ProviderNameNotIn...))
	}
	if selector.ProviderNameContains != nil && *selector.ProviderNameContains != "" {
		predicates = append(predicates, providermodelcredential.ProviderNameContains(*selector.ProviderNameContains))
	}
	if selector.ModelName != nil && *selector.ModelName != "" {
		predicates = append(predicates, providermodelcredential.ModelName(*selector.ModelName))
	}
	if len(selector.ModelNameIn) > 0 {
		predicates = append(predicates, providermodelcredential.ModelNameIn(selector.ModelNameIn...))
	}
	if selector.ModelNameContains != nil && *selector.ModelNameContains != "" {
		predicates = append(predicates, providermodelcredential.ModelNameContains(*selector.ModelNameContains))
	}
	if selector.ModelType != nil && *selector.ModelType != "" {
		predicates = append(predicates, providermodelcredential.ModelType(*selector.ModelType))
	}
	if len(selector.ModelTypeIn) > 0 {
		predicates = append(predicates, providermodelcredential.ModelTypeIn(selector.ModelTypeIn...))
	}
	if selector.ModelTypeContains != nil && *selector.ModelTypeContains != "" {
		predicates = append(predicates, providermodelcredential.ModelTypeContains(*selector.ModelTypeContains))
	}
	if selector.CredentialName != nil && *selector.CredentialName != "" {
		predicates = append(predicates, providermodelcredential.CredentialName(*selector.CredentialName))
	}
	if len(selector.CredentialNameIn) > 0 {
		predicates = append(predicates, providermodelcredential.CredentialNameIn(selector.CredentialNameIn...))
	}
	if selector.CredentialNameContains != nil && *selector.CredentialNameContains != "" {
		predicates = append(predicates, providermodelcredential.CredentialNameContains(*selector.CredentialNameContains))
	}
	if selector.CredentialNameNotContains != nil && *selector.CredentialNameNotContains != "" {
		predicates = append(predicates, providermodelcredential.Not(providermodelcredential.CredentialNameContains(*selector.CredentialNameNotContains)))
	}
	return predicates, nil
}

func applyFields(builder *dify_ent.ProviderModelCredentialCreate, fields *dify.ProviderModelCredentialFields) error {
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
	if fields.CredentialName != nil {
		builder.SetCredentialName(*fields.CredentialName)
	}
	if fields.EncryptedConfig != nil {
		builder.SetEncryptedConfig(*fields.EncryptedConfig)
	}
	return nil
}

func applyUpdateFields(builder *dify_ent.ProviderModelCredentialUpdate, fields *dify.ProviderModelCredentialFields) error {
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
	if fields.CredentialName != nil {
		builder.SetCredentialName(*fields.CredentialName)
	}
	if fields.EncryptedConfig != nil {
		builder.SetEncryptedConfig(*fields.EncryptedConfig)
	}
	return nil
}

func convertEntToBiz(p *dify_ent.ProviderModelCredential) *dify.ProviderModelCredential {
	return &dify.ProviderModelCredential{
		ID:              p.ID.String(),
		TenantID:        p.TenantID,
		ProviderName:    p.ProviderName,
		ModelName:       p.ModelName,
		ModelType:       p.ModelType,
		CredentialName:  p.CredentialName,
		EncryptedConfig: p.EncryptedConfig,
		CreatedAt:       p.CreatedAt,
		UpdatedAt:       p.UpdatedAt,
	}
}

func convertEntsToBiz(credentials []*dify_ent.ProviderModelCredential) []*dify.ProviderModelCredential {
	res := make([]*dify.ProviderModelCredential, 0, len(credentials))
	for _, p := range credentials {
		res = append(res, convertEntToBiz(p))
	}
	return res
}
