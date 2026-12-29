package provider

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	dify_predicate "github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/provider"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
	"github.com/pkg/errors"
)

type Repo interface {
	data.TransactionalRepository[Repo]
	Get(ctx context.Context, selector *dify.ProviderSelector) (*dify.Provider, error)
	ListWithoutPagination(ctx context.Context, selector *dify.ProviderSelector) ([]*dify.Provider, error)
	Exists(ctx context.Context, selector *dify.ProviderSelector) (bool, error)
	Create(ctx context.Context, fields *dify.ProviderFields) (*dify.Provider, error)
	Update(ctx context.Context, selector *dify.ProviderSelector, fields *dify.ProviderFields) error
	Delete(ctx context.Context, selector *dify.ProviderSelector) error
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

func (r *repo) Get(ctx context.Context, selector *dify.ProviderSelector) (*dify.Provider, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	p, err := r.client().Provider.Query().Where(predicates...).First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, pcerrors.ErrDifyProviderNotFound
		}
		return nil, errors.Wrap(err, "failed to get provider")
	}
	return convertEntToBiz(p), nil
}

func (r *repo) ListWithoutPagination(ctx context.Context, selector *dify.ProviderSelector) ([]*dify.Provider, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return nil, err
	}
	providers, err := r.client().Provider.Query().Where(predicates...).All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list providers")
	}
	return convertEntsToBiz(providers), nil
}

func (r *repo) Exists(ctx context.Context, selector *dify.ProviderSelector) (bool, error) {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return false, err
	}
	return r.client().Provider.Query().Where(predicates...).Exist(ctx)
}

func (r *repo) Create(ctx context.Context, fields *dify.ProviderFields) (*dify.Provider, error) {
	now := time.Now().UTC()
	builder := r.client().Provider.Create().SetCreatedAt(now).SetUpdatedAt(now)
	applyFields(builder, fields)
	entProvider, err := builder.Save(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create provider")
	}
	return convertEntToBiz(entProvider), nil
}

func (r *repo) Update(ctx context.Context, selector *dify.ProviderSelector, fields *dify.ProviderFields) error {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return err
	}
	builder := r.client().Provider.Update().Where(predicates...).SetUpdatedAt(time.Now().UTC())
	applyUpdateFields(builder, fields)
	_, err = builder.Save(ctx)
	return errors.Wrap(err, "failed to update provider")
}

func (r *repo) Delete(ctx context.Context, selector *dify.ProviderSelector) error {
	predicates, err := r.buildSelector(selector)
	if err != nil {
		return err
	}
	_, err = r.client().Provider.Delete().Where(predicates...).Exec(ctx)
	return errors.Wrap(err, "failed to delete provider")
}

func (r *repo) buildSelector(selector *dify.ProviderSelector) ([]dify_predicate.Provider, error) {
	predicates := make([]dify_predicate.Provider, 0, 6)
	if selector == nil {
		return predicates, nil
	}
	if selector.ID != nil && *selector.ID != "" {
		uid, err := uuid.Parse(*selector.ID)
		if err != nil {
			return nil, pcerrors.ErrInvalidID
		}
		predicates = append(predicates, provider.ID(uid))
	}
	if selector.TenantID != nil && *selector.TenantID != "" {
		predicates = append(predicates, provider.TenantID(*selector.TenantID))
	}
	if selector.ProviderName != nil && *selector.ProviderName != "" {
		predicates = append(predicates, provider.ProviderName(*selector.ProviderName))
	}
	if selector.ProviderType != nil && *selector.ProviderType != "" {
		predicates = append(predicates, provider.ProviderType(*selector.ProviderType))
	}
	if selector.CredentialID != nil && *selector.CredentialID != "" {
		uid, err := uuid.Parse(*selector.CredentialID)
		if err != nil {
			return nil, pcerrors.ErrInvalidID
		}
		predicates = append(predicates, provider.CredentialID(uid))
	}
	if len(selector.CredentialIDIn) > 0 {
		uids := make([]uuid.UUID, 0, len(selector.CredentialIDIn))
		for _, id := range selector.CredentialIDIn {
			uid, err := uuid.Parse(id)
			if err != nil {
				return nil, pcerrors.ErrInvalidID
			}
			uids = append(uids, uid)
		}
		predicates = append(predicates, provider.CredentialIDIn(uids...))
	}
	return predicates, nil
}

func applyFields(builder *dify_ent.ProviderCreate, fields *dify.ProviderFields) {
	if fields.TenantID != nil {
		builder.SetTenantID(*fields.TenantID)
	}
	if fields.ProviderName != nil {
		builder.SetProviderName(*fields.ProviderName)
	}
	if fields.ProviderType != nil {
		builder.SetProviderType(*fields.ProviderType)
	}
	if fields.IsValid != nil {
		builder.SetIsValid(*fields.IsValid)
	}
	if fields.CredentialID != nil && *fields.CredentialID != "" {
		builder.SetCredentialID(uuid.MustParse(*fields.CredentialID))
	}
}

func applyUpdateFields(builder *dify_ent.ProviderUpdate, fields *dify.ProviderFields) {
	if fields.TenantID != nil {
		builder.SetTenantID(*fields.TenantID)
	}
	if fields.ProviderName != nil {
		builder.SetProviderName(*fields.ProviderName)
	}
	if fields.ProviderType != nil {
		builder.SetProviderType(*fields.ProviderType)
	}
	if fields.IsValid != nil {
		builder.SetIsValid(*fields.IsValid)
	}
	if fields.CredentialID != nil {
		if *fields.CredentialID == "" {
			builder.ClearCredentialID()
		} else {
			builder.SetCredentialID(uuid.MustParse(*fields.CredentialID))
		}
	}
}

func convertEntToBiz(p *dify_ent.Provider) *dify.Provider {
	result := &dify.Provider{
		ID:           p.ID.String(),
		TenantID:     p.TenantID,
		ProviderName: p.ProviderName,
		ProviderType: p.ProviderType,
		IsValid:      p.IsValid,
		CreatedAt:    p.CreatedAt,
		UpdatedAt:    p.UpdatedAt,
	}
	if p.CredentialID != nil {
		result.CredentialID = p.CredentialID.String()
	}
	return result
}

func convertEntsToBiz(providers []*dify_ent.Provider) []*dify.Provider {
	result := make([]*dify.Provider, 0, len(providers))
	for _, provider := range providers {
		result = append(result, convertEntToBiz(provider))
	}
	return result
}
