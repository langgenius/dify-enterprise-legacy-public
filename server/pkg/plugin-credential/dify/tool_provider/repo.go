package toolprovider

import (
	"context"
	"log/slog"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difybuiltintoolprovider"
	dify_predicate "github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
	"github.com/pkg/errors"
)

// Repo provides data access for tool provider credentials in dify database.
type Repo interface {
	data.TransactionalRepository[Repo]
	Get(ctx context.Context, selector *dify.BuiltinToolProviderSelector) (*dify.BuiltinToolProvider, error)
	List(ctx context.Context, selector *dify.BuiltinToolProviderSelector, offset int, limit int) ([]*dify.BuiltinToolProvider, error)
	ListWithoutPagination(ctx context.Context, selector *dify.BuiltinToolProviderSelector) ([]*dify.BuiltinToolProvider, error)
	Count(ctx context.Context, selector *dify.BuiltinToolProviderSelector) (int, error)
	Exists(ctx context.Context, selector *dify.BuiltinToolProviderSelector) (bool, error)
	Create(ctx context.Context, fields *dify.BuiltinToolProviderFields) (*dify.BuiltinToolProvider, error)
	CreateBulk(ctx context.Context, fieldsList []*dify.BuiltinToolProviderFields) ([]*dify.BuiltinToolProvider, error)
	Update(ctx context.Context, selector *dify.BuiltinToolProviderSelector, fields *dify.BuiltinToolProviderFields) error
	Delete(ctx context.Context, selector *dify.BuiltinToolProviderSelector) error
	SetDefaultAPIKey(ctx context.Context, tenantID, provider, credentialID string) error
}

type repo struct {
	difyClient *dify_ent.Client
	tx         *dify_ent.Tx
	logger     *slog.Logger
}

// NewRepo creates a new tool provider repository.
func NewRepo(difyClient data.DifyClient, logger *slog.Logger) Repo {
	return &repo{
		difyClient: difyClient,
		logger:     logger,
	}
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

func (r *repo) GetTx() data.Transaction {
	return r.tx
}

func (r *repo) Unwrap() Repo {
	return r
}

func (r *repo) Get(ctx context.Context, selector *dify.BuiltinToolProviderSelector) (*dify.BuiltinToolProvider, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	provider, err := r.client().DifyBuiltinToolProvider.Query().Where(predicates...).First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, pcerrors.ErrBuiltinToolProviderNotFound
		}
		return nil, errors.Wrap(err, "failed to get builtin tool provider")
	}
	return convertEntToBiz(provider), nil
}

func (r *repo) List(ctx context.Context, selector *dify.BuiltinToolProviderSelector, offset int, limit int) ([]*dify.BuiltinToolProvider, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	query := r.client().DifyBuiltinToolProvider.Query().
		Where(predicates...).
		Order(dify_ent.Desc(difybuiltintoolprovider.FieldCreatedAt)).
		Offset(offset)
	if limit > 0 {
		query = query.Limit(limit)
	}
	providers, err := query.All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list builtin tool providers")
	}
	return convertEntsToBiz(providers), nil
}

func (r *repo) ListWithoutPagination(ctx context.Context, selector *dify.BuiltinToolProviderSelector) ([]*dify.BuiltinToolProvider, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	providers, err := r.client().DifyBuiltinToolProvider.Query().Where(predicates...).All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list builtin tool providers")
	}
	return convertEntsToBiz(providers), nil
}

func (r *repo) Count(ctx context.Context, selector *dify.BuiltinToolProviderSelector) (int, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return 0, err
	}
	return r.client().DifyBuiltinToolProvider.Query().Where(predicates...).Count(ctx)
}

func (r *repo) Exists(ctx context.Context, selector *dify.BuiltinToolProviderSelector) (bool, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return false, err
	}
	return r.client().DifyBuiltinToolProvider.Query().Where(predicates...).Exist(ctx)
}

func (r *repo) Create(ctx context.Context, fields *dify.BuiltinToolProviderFields) (*dify.BuiltinToolProvider, error) {
	now := time.Now().UTC()
	builder := r.client().DifyBuiltinToolProvider.Create().SetCreatedAt(now).SetUpdatedAt(now)
	if fields.ID != "" {
		id, err := uuid.Parse(fields.ID)
		if err != nil || id == uuid.Nil {
			return nil, pcerrors.ErrInvalidID
		}
		builder.SetID(id)
	}
	applyFields(builder, fields)
	provider, err := builder.Save(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create builtin tool provider")
	}
	return convertEntToBiz(provider), nil
}

func (r *repo) CreateBulk(ctx context.Context, fieldsList []*dify.BuiltinToolProviderFields) ([]*dify.BuiltinToolProvider, error) {
	if len(fieldsList) == 0 {
		return []*dify.BuiltinToolProvider{}, nil
	}
	now := time.Now().UTC()
	builders := make([]*dify_ent.DifyBuiltinToolProviderCreate, 0, len(fieldsList))
	for _, fields := range fieldsList {
		if fields == nil {
			continue
		}
		builder := r.client().DifyBuiltinToolProvider.Create().SetCreatedAt(now).SetUpdatedAt(now)
		applyFields(builder, fields)
		builders = append(builders, builder)
	}
	if len(builders) == 0 {
		return []*dify.BuiltinToolProvider{}, nil
	}
	providers, err := r.client().DifyBuiltinToolProvider.CreateBulk(builders...).Save(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to bulk create builtin tool providers")
	}
	return convertEntsToBiz(providers), nil
}

// SetDefaultAPIKey serializes switches for one workspace and provider, even when
// no credential was explicitly selected before the first concurrent requests.
func (r *repo) SetDefaultAPIKey(ctx context.Context, tenantID, provider, credentialID string) error {
	id, err := uuid.Parse(credentialID)
	if err != nil || id == uuid.Nil || tenantID == "" || provider == "" {
		return pcerrors.ErrInvalidID
	}
	tx, err := r.client().Tx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	scope := difybuiltintoolprovider.And(
		difybuiltintoolprovider.TenantID(tenantID), difybuiltintoolprovider.Provider(provider),
	)
	rows, err := tx.DifyBuiltinToolProvider.Query().Where(scope, func(s *entsql.Selector) {
		if s.Dialect() != dialect.SQLite {
			s.ForUpdate()
		}
	}).Unique(false).Order(dify_ent.Asc(difybuiltintoolprovider.FieldID)).
		Select(difybuiltintoolprovider.FieldID, difybuiltintoolprovider.FieldCredentialType, difybuiltintoolprovider.FieldIsDefault).
		All(ctx)
	if err != nil {
		return err
	}
	var target *dify_ent.DifyBuiltinToolProvider
	for _, row := range rows {
		if row.ID == id {
			target = row
			break
		}
	}
	if target == nil {
		return pcerrors.ErrBuiltinToolProviderNotFound
	}
	if target.CredentialType != "api-key" {
		return pcerrors.ErrUnsupportedCredentialType
	}
	now := time.Now().UTC()
	if err := tx.DifyBuiltinToolProvider.Update().
		Where(scope, difybuiltintoolprovider.IDNEQ(id), difybuiltintoolprovider.IsDefault(true)).
		SetIsDefault(false).SetUpdatedAt(now).Exec(ctx); err != nil {
		return err
	}
	if !target.IsDefault {
		if err := tx.DifyBuiltinToolProvider.UpdateOneID(id).Where(scope).
			SetIsDefault(true).SetUpdatedAt(now).Exec(ctx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *repo) Update(ctx context.Context, selector *dify.BuiltinToolProviderSelector, fields *dify.BuiltinToolProviderFields) error {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return err
	}
	builder := r.client().DifyBuiltinToolProvider.Update().Where(predicates...).SetUpdatedAt(time.Now().UTC())
	applyUpdateFields(builder, fields)
	_, err = builder.Save(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to update builtin tool provider")
	}
	return nil
}

func (r *repo) Delete(ctx context.Context, selector *dify.BuiltinToolProviderSelector) error {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return err
	}
	_, err = r.client().DifyBuiltinToolProvider.Delete().Where(predicates...).Exec(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to delete builtin tool provider")
	}
	return nil
}

func (r *repo) buildSelector(selector *dify.BuiltinToolProviderSelector) ([]dify_predicate.DifyBuiltinToolProvider, error) {
	predicates := make([]dify_predicate.DifyBuiltinToolProvider, 0, 10)
	if selector == nil {
		return predicates, nil
	}
	if selector.ID != nil && *selector.ID != "" {
		uid, err := uuid.Parse(*selector.ID)
		if err != nil {
			return nil, pcerrors.ErrInvalidID
		}
		predicates = append(predicates, difybuiltintoolprovider.ID(uid))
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
		predicates = append(predicates, difybuiltintoolprovider.IDIn(ids...))
	}
	if selector.IDNotEQ != nil && *selector.IDNotEQ != "" {
		uid, err := uuid.Parse(*selector.IDNotEQ)
		if err != nil {
			return nil, pcerrors.ErrInvalidID
		}
		predicates = append(predicates, difybuiltintoolprovider.IDNEQ(uid))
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
		predicates = append(predicates, difybuiltintoolprovider.IDNotIn(ids...))
	}
	if selector.Name != nil && *selector.Name != "" {
		predicates = append(predicates, difybuiltintoolprovider.Name(*selector.Name))
	}
	if len(selector.NameIn) > 0 {
		predicates = append(predicates, difybuiltintoolprovider.NameIn(selector.NameIn...))
	}
	if selector.NameContains != nil && *selector.NameContains != "" {
		predicates = append(predicates, difybuiltintoolprovider.NameContains(*selector.NameContains))
	}
	if selector.NameNotContains != nil && *selector.NameNotContains != "" {
		predicates = append(predicates, difybuiltintoolprovider.Not(difybuiltintoolprovider.NameContains(*selector.NameNotContains)))
	}
	if selector.TenantID != nil && *selector.TenantID != "" {
		predicates = append(predicates, difybuiltintoolprovider.TenantID(*selector.TenantID))
	}
	if len(selector.TenantIDIn) > 0 {
		predicates = append(predicates, difybuiltintoolprovider.TenantIDIn(selector.TenantIDIn...))
	}
	if len(selector.TenantIDNotIn) > 0 {
		predicates = append(predicates, difybuiltintoolprovider.TenantIDNotIn(selector.TenantIDNotIn...))
	}
	if selector.UserID != nil && *selector.UserID != "" {
		predicates = append(predicates, difybuiltintoolprovider.UserID(*selector.UserID))
	}
	if len(selector.UserIDIn) > 0 {
		predicates = append(predicates, difybuiltintoolprovider.UserIDIn(selector.UserIDIn...))
	}
	if len(selector.UserIDNotIn) > 0 {
		predicates = append(predicates, difybuiltintoolprovider.UserIDNotIn(selector.UserIDNotIn...))
	}
	if selector.Provider != nil && *selector.Provider != "" {
		predicates = append(predicates, difybuiltintoolprovider.Provider(*selector.Provider))
	}
	if len(selector.ProviderIn) > 0 {
		predicates = append(predicates, difybuiltintoolprovider.ProviderIn(selector.ProviderIn...))
	}
	if len(selector.ProviderNotIn) > 0 {
		predicates = append(predicates, difybuiltintoolprovider.ProviderNotIn(selector.ProviderNotIn...))
	}
	if selector.CredentialType != nil && *selector.CredentialType != "" {
		predicates = append(predicates, difybuiltintoolprovider.CredentialType(*selector.CredentialType))
	}
	if len(selector.CredentialTypeIn) > 0 {
		predicates = append(predicates, difybuiltintoolprovider.CredentialTypeIn(selector.CredentialTypeIn...))
	}
	if len(selector.CredentialTypeNotIn) > 0 {
		predicates = append(predicates, difybuiltintoolprovider.CredentialTypeNotIn(selector.CredentialTypeNotIn...))
	}
	if selector.IsDefault != nil {
		predicates = append(predicates, difybuiltintoolprovider.IsDefault(*selector.IsDefault))
	}
	if selector.ExpiresAt != nil {
		predicates = append(predicates, difybuiltintoolprovider.ExpiresAt(*selector.ExpiresAt))
	}
	if selector.ExpiresAtGt != nil {
		predicates = append(predicates, difybuiltintoolprovider.ExpiresAtGT(*selector.ExpiresAtGt))
	}
	if selector.ExpiresAtLt != nil {
		predicates = append(predicates, difybuiltintoolprovider.ExpiresAtLT(*selector.ExpiresAtLt))
	}
	return predicates, nil
}

func applyFields(builder *dify_ent.DifyBuiltinToolProviderCreate, fields *dify.BuiltinToolProviderFields) {
	if fields.Name != nil {
		builder.SetName(*fields.Name)
	}
	if fields.TenantID != nil {
		builder.SetTenantID(*fields.TenantID)
	}
	if fields.UserID != nil {
		builder.SetUserID(*fields.UserID)
	}
	if fields.Provider != nil {
		builder.SetProvider(*fields.Provider)
	}
	if fields.EncryptedCredentials != nil {
		builder.SetEncryptedCredentials(*fields.EncryptedCredentials)
	}
	if fields.IsDefault != nil {
		builder.SetIsDefault(*fields.IsDefault)
	}
	if fields.CredentialType != nil {
		builder.SetCredentialType(*fields.CredentialType)
	}
	if fields.ExpiresAt != nil {
		builder.SetExpiresAt(*fields.ExpiresAt)
	}
}

func applyUpdateFields(builder *dify_ent.DifyBuiltinToolProviderUpdate, fields *dify.BuiltinToolProviderFields) {
	if fields.Name != nil {
		builder.SetName(*fields.Name)
	}
	if fields.EncryptedCredentials != nil {
		builder.SetEncryptedCredentials(*fields.EncryptedCredentials)
	}
	if fields.IsDefault != nil {
		builder.SetIsDefault(*fields.IsDefault)
	}
	if fields.CredentialType != nil {
		builder.SetCredentialType(*fields.CredentialType)
	}
	if fields.ExpiresAt != nil {
		builder.SetExpiresAt(*fields.ExpiresAt)
	}
}

func convertEntToBiz(p *dify_ent.DifyBuiltinToolProvider) *dify.BuiltinToolProvider {
	return &dify.BuiltinToolProvider{
		ID:                   p.ID.String(),
		Name:                 p.Name,
		TenantID:             p.TenantID,
		UserID:               p.UserID,
		Provider:             p.Provider,
		EncryptedCredentials: p.EncryptedCredentials,
		CreatedAt:            p.CreatedAt,
		UpdatedAt:            p.UpdatedAt,
		IsDefault:            p.IsDefault,
		CredentialType:       p.CredentialType,
		ExpiresAt:            p.ExpiresAt,
	}
}

func convertEntsToBiz(providers []*dify_ent.DifyBuiltinToolProvider) []*dify.BuiltinToolProvider {
	res := make([]*dify.BuiltinToolProvider, 0, len(providers))
	for _, p := range providers {
		res = append(res, convertEntToBiz(p))
	}
	return res
}
