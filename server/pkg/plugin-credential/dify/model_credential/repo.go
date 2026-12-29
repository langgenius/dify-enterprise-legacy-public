package modelcredential

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyprovidercredential"
	dify_predicate "github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
	"github.com/pkg/errors"
)

// Repo provides data access for model credentials in dify database.
type Repo interface {
	data.TransactionalRepository[Repo]
	Get(ctx context.Context, selector *dify.ProviderCredentialSelector) (*dify.ProviderCredential, error)
	List(ctx context.Context, selector *dify.ProviderCredentialSelector, offset int, limit int) ([]*dify.ProviderCredential, error)
	ListWithoutPagination(ctx context.Context, selector *dify.ProviderCredentialSelector) ([]*dify.ProviderCredential, error)
	Count(ctx context.Context, selector *dify.ProviderCredentialSelector) (int, error)
	Exists(ctx context.Context, selector *dify.ProviderCredentialSelector) (bool, error)
	Create(ctx context.Context, fields *dify.ProviderCredentialFields) (*dify.ProviderCredential, error)
	Update(ctx context.Context, selector *dify.ProviderCredentialSelector, fields *dify.ProviderCredentialFields) error
	Delete(ctx context.Context, selector *dify.ProviderCredentialSelector) error
	WithTx(ctx context.Context, fn func(tx *dify_ent.Tx) error) error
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

func (r *repo) Get(ctx context.Context, selector *dify.ProviderCredentialSelector) (*dify.ProviderCredential, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	provider, err := r.client().DifyProviderCredential.Query().Where(predicates...).First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, pcerrors.ErrDifyProviderCredentialNotFound
		}
		return nil, errors.Wrap(err, "failed to get provider credential")
	}
	return convertEntToBiz(provider), nil
}

func (r *repo) List(ctx context.Context, selector *dify.ProviderCredentialSelector, offset int, limit int) ([]*dify.ProviderCredential, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	query := r.client().DifyProviderCredential.Query().
		Where(predicates...).
		Order(dify_ent.Desc(difyprovidercredential.FieldCreatedAt)).
		Offset(offset)
	if limit > 0 {
		query = query.Limit(limit)
	}
	providers, err := query.All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list provider credentials")
	}
	return convertEntsToBiz(providers), nil
}

func (r *repo) ListWithoutPagination(ctx context.Context, selector *dify.ProviderCredentialSelector) ([]*dify.ProviderCredential, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	providers, err := r.client().DifyProviderCredential.Query().Where(predicates...).All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list provider credentials")
	}
	return convertEntsToBiz(providers), nil
}

func (r *repo) Count(ctx context.Context, selector *dify.ProviderCredentialSelector) (int, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return 0, err
	}
	return r.client().DifyProviderCredential.Query().Where(predicates...).Count(ctx)
}

func (r *repo) Exists(ctx context.Context, selector *dify.ProviderCredentialSelector) (bool, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return false, err
	}
	return r.client().DifyProviderCredential.Query().Where(predicates...).Exist(ctx)
}

func (r *repo) Create(ctx context.Context, fields *dify.ProviderCredentialFields) (*dify.ProviderCredential, error) {
	now := time.Now().UTC()
	builder := r.client().DifyProviderCredential.Create().SetCreatedAt(now).SetUpdatedAt(now)
	if fields.ID != "" {
		id, err := uuid.Parse(fields.ID)
		if err != nil {
			return nil, err
		}
		builder.SetID(id)
	}
	applyFields(builder, fields)
	entProvider, err := builder.Save(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create provider credential")
	}
	return convertEntToBiz(entProvider), nil
}

func (r *repo) Update(ctx context.Context, selector *dify.ProviderCredentialSelector, fields *dify.ProviderCredentialFields) error {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return err
	}
	builder := r.client().DifyProviderCredential.Update().Where(predicates...).SetUpdatedAt(time.Now().UTC())
	applyUpdateFields(builder, fields)
	changed, err := builder.Save(ctx)
	if err == nil && changed == 0 && selector.ID != nil && selector.TenantID != nil {
		return errors.New("workspace credential projection not found")
	}
	return errors.Wrap(err, "failed to update provider credential")
}

func (r *repo) Delete(ctx context.Context, selector *dify.ProviderCredentialSelector) error {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return err
	}
	_, err = r.client().DifyProviderCredential.Delete().Where(predicates...).Exec(ctx)
	return errors.Wrap(err, "failed to delete provider credential")
}

func (r *repo) WithTx(ctx context.Context, fn func(tx *dify_ent.Tx) error) error {
	tx, err := r.difyClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if v := recover(); v != nil {
			tx.Rollback()
			panic(v)
		}
	}()
	if err := fn(tx); err != nil {
		if rerr := tx.Rollback(); rerr != nil {
			err = fmt.Errorf("%w: rolling back transaction: %w", err, rerr)
		}
		return err
	}
	return tx.Commit()
}

func (r *repo) buildSelector(selector *dify.ProviderCredentialSelector) ([]dify_predicate.DifyProviderCredential, error) {
	predicates := make([]dify_predicate.DifyProviderCredential, 0, 10)
	if selector == nil {
		return predicates, nil
	}
	if selector.ID != nil && *selector.ID != "" {
		uid, err := uuid.Parse(*selector.ID)
		if err != nil {
			return nil, pcerrors.ErrInvalidID
		}
		predicates = append(predicates, difyprovidercredential.ID(uid))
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
		predicates = append(predicates, difyprovidercredential.IDIn(ids...))
	}
	if selector.IDNotEQ != nil && *selector.IDNotEQ != "" {
		uid, err := uuid.Parse(*selector.IDNotEQ)
		if err != nil {
			return nil, pcerrors.ErrInvalidID
		}
		predicates = append(predicates, difyprovidercredential.IDNEQ(uid))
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
		predicates = append(predicates, difyprovidercredential.IDNotIn(ids...))
	}
	if selector.CredentialName != nil && *selector.CredentialName != "" {
		predicates = append(predicates, difyprovidercredential.CredentialName(*selector.CredentialName))
	}
	if len(selector.CredentialNameIn) > 0 {
		predicates = append(predicates, difyprovidercredential.CredentialNameIn(selector.CredentialNameIn...))
	}
	if selector.CredentialNameContains != nil && *selector.CredentialNameContains != "" {
		predicates = append(predicates, difyprovidercredential.CredentialNameContains(*selector.CredentialNameContains))
	}
	if selector.CredentialNameNotContains != nil && *selector.CredentialNameNotContains != "" {
		predicates = append(predicates, difyprovidercredential.Not(difyprovidercredential.CredentialNameContains(*selector.CredentialNameNotContains)))
	}
	if selector.TenantID != nil && *selector.TenantID != "" {
		predicates = append(predicates, difyprovidercredential.TenantID(*selector.TenantID))
	}
	if len(selector.TenantIDIn) > 0 {
		predicates = append(predicates, difyprovidercredential.TenantIDIn(selector.TenantIDIn...))
	}
	if len(selector.TenantIDNotIn) > 0 {
		predicates = append(predicates, difyprovidercredential.TenantIDNotIn(selector.TenantIDNotIn...))
	}
	if selector.ProviderName != nil && *selector.ProviderName != "" {
		predicates = append(predicates, difyprovidercredential.ProviderName(*selector.ProviderName))
	}
	if len(selector.ProviderNameIn) > 0 {
		predicates = append(predicates, difyprovidercredential.ProviderNameIn(selector.ProviderNameIn...))
	}
	if len(selector.ProviderNameNotIn) > 0 {
		predicates = append(predicates, difyprovidercredential.ProviderNameNotIn(selector.ProviderNameNotIn...))
	}
	if selector.ProviderNameContains != nil && *selector.ProviderNameContains != "" {
		predicates = append(predicates, difyprovidercredential.ProviderNameContains(*selector.ProviderNameContains))
	}
	return predicates, nil
}

func applyFields(builder *dify_ent.DifyProviderCredentialCreate, fields *dify.ProviderCredentialFields) {
	if fields.CredentialName != nil {
		builder.SetCredentialName(*fields.CredentialName)
	}
	if fields.TenantID != nil {
		builder.SetTenantID(*fields.TenantID)
	}
	if fields.ProviderName != nil {
		builder.SetProviderName(*fields.ProviderName)
	}
	if fields.EncryptedConfig != nil {
		builder.SetEncryptedConfig(*fields.EncryptedConfig)
	}
}

func applyUpdateFields(builder *dify_ent.DifyProviderCredentialUpdate, fields *dify.ProviderCredentialFields) {
	if fields.CredentialName != nil {
		builder.SetCredentialName(*fields.CredentialName)
	}
	if fields.EncryptedConfig != nil {
		builder.SetEncryptedConfig(*fields.EncryptedConfig)
	}
}

func convertEntToBiz(p *dify_ent.DifyProviderCredential) *dify.ProviderCredential {
	return &dify.ProviderCredential{
		ID:              p.ID.String(),
		TenantID:        p.TenantID,
		ProviderName:    p.ProviderName,
		CredentialName:  p.CredentialName,
		EncryptedConfig: p.EncryptedConfig,
		CreatedAt:       p.CreatedAt,
		UpdatedAt:       p.UpdatedAt,
	}
}

func convertEntsToBiz(credentials []*dify_ent.DifyProviderCredential) []*dify.ProviderCredential {
	res := make([]*dify.ProviderCredential, 0, len(credentials))
	for _, p := range credentials {
		res = append(res, convertEntToBiz(p))
	}
	return res
}
