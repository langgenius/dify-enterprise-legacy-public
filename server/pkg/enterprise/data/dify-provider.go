package data

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	dify_predicate "github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/provider"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
)

type providerRepo struct {
	data   *Data
	logger *slog.Logger
}

func NewProviderRepo(data *Data, logger *slog.Logger) biz.ProviderRepo {
	return &providerRepo{
		data:   data,
		logger: logger,
	}
}

func (b *providerRepo) Create(ctx context.Context, p *biz.Provider) (*biz.Provider, error) {
	builder := b.data.difyClient.Provider.Create().
		SetTenantID(p.TenantID).
		SetProviderName(p.ProviderName).
		SetProviderType(p.ProviderType).
		SetIsValid(p.IsValid)

	if p.CredentialID != "" {
		builder.SetCredentialID(uuid.MustParse(p.CredentialID))
	} else {
		builder.SetNillableCredentialID(nil)
	}

	entProvider, err := builder.Save(ctx)
	if err != nil {
		return nil, err
	}
	return convertProviderToBiz(entProvider), nil
}

func (b *providerRepo) Update(ctx context.Context, selector *biz.ProviderSelector, fields *biz.ProviderFields) error {
	predicates, err := b.buildSelector(ctx, selector)
	if err != nil {
		return err
	}
	updateBuilder := b.data.difyClient.Provider.Update().
		Where(predicates...).
		SetUpdatedAt(time.Now().UTC())

	if fields.TenantID != nil {
		updateBuilder.SetTenantID(*fields.TenantID)
	}
	if fields.ProviderName != nil {
		updateBuilder.SetProviderName(*fields.ProviderName)
	}
	if fields.ProviderType != nil {
		updateBuilder.SetProviderType(*fields.ProviderType)
	}

	if fields.CredentialID != nil {
		if *fields.CredentialID == "null" {
			updateBuilder.SetNillableCredentialID(nil)
		} else {
			updateBuilder.SetCredentialID(uuid.MustParse(*fields.CredentialID))
		}
	}

	_, err = updateBuilder.Save(ctx)
	return err
}

func (b *providerRepo) Delete(ctx context.Context, selector *biz.ProviderSelector) error {
	predicates, err := b.buildSelector(ctx, selector)
	if err != nil {
		return err
	}

	_, err = b.data.difyClient.Provider.Delete().
		Where(predicates...).
		Exec(ctx)
	return err
}

func (b *providerRepo) Get(ctx context.Context, selector *biz.ProviderSelector) (*biz.Provider, error) {
	predicates, err := b.buildSelector(ctx, selector)
	if err != nil {
		return nil, err
	}

	p, err := b.data.difyClient.Provider.Query().
		Where(predicates...).
		First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, err
		}
		return nil, err
	}
	return convertProviderToBiz(p), nil
}

func (b *providerRepo) buildSelector(ctx context.Context, selector *biz.ProviderSelector) ([]dify_predicate.Provider, error) {
	predicates := make([]dify_predicate.Provider, 0, 10)
	if selector == nil {
		return predicates, nil
	}

	if selector.ID != "" {
		uid, err := uuid.Parse(selector.ID)
		if err != nil {
			return nil, errors.ErrorInvalidID
		}
		predicates = append(predicates, provider.ID(uid))
	}

	if selector.TenantID != "" {
		predicates = append(predicates, provider.TenantID(selector.TenantID))
	}

	if selector.ProviderName != "" {
		predicates = append(predicates, provider.ProviderName(selector.ProviderName))
	}

	if selector.ProviderType != "" {
		predicates = append(predicates, provider.ProviderType(selector.ProviderType))
	}

	if selector.CredentialID != "" {
		predicates = append(predicates, provider.CredentialID(uuid.MustParse(selector.CredentialID)))
	}

	if selector.CredentialIDIn != nil && len(selector.CredentialIDIn) > 0 {
		ids := make([]uuid.UUID, len(selector.CredentialIDIn))
		for i, id := range selector.CredentialIDIn {
			ids[i] = uuid.MustParse(id)
		}
		predicates = append(predicates, provider.CredentialIDIn(ids...))
	}

	return predicates, nil
}

func convertProviderToBiz(p *dify_ent.Provider) *biz.Provider {
	resp := &biz.Provider{
		ID:           p.ID.String(),
		TenantID:     p.TenantID,
		ProviderName: p.ProviderName,
		ProviderType: p.ProviderType,
		IsValid:      p.IsValid,
		CreatedAt:    p.CreatedAt,
		UpdatedAt:    p.UpdatedAt,
	}
	if p.CredentialID != nil {
		resp.CredentialID = p.CredentialID.String()
	}

	return resp
}

func convertProvidersToBiz(providers []*dify_ent.Provider) []*biz.Provider {
	res := []*biz.Provider{}
	for _, p := range providers {
		res = append(res, convertProviderToBiz(p))
	}
	return res
}

func (b *providerRepo) Exists(ctx context.Context, selector *biz.ProviderSelector) (bool, error) {
	predicates, err := b.buildSelector(ctx, selector)
	if err != nil {
		return false, err
	}

	return b.data.difyClient.Provider.Query().
		Where(predicates...).
		Exist(ctx)
}

func (b *providerRepo) CreateWithTx(ctx context.Context, tx *dify_ent.Tx, p *biz.Provider) (*biz.Provider, error) {
	builder := tx.Provider.Create().
		SetTenantID(p.TenantID).
		SetProviderName(p.ProviderName).
		SetProviderType(p.ProviderType).
		SetIsValid(p.IsValid)
	if p.CredentialID != "" {
		builder.SetCredentialID(uuid.MustParse(p.CredentialID))
	} else {
		builder.SetNillableCredentialID(nil)
	}
	entProvider, err := builder.Save(ctx)
	if err != nil {
		return nil, err
	}
	return convertProviderToBiz(entProvider), nil
}

func (b *providerRepo) UpdateWithTx(ctx context.Context, tx *dify_ent.Tx, selector *biz.ProviderSelector, fields *biz.ProviderFields) error {
	predicates, err := b.buildSelector(ctx, selector)
	if err != nil {
		return err
	}

	updateBuilder := tx.Provider.Update().
		Where(predicates...).
		SetUpdatedAt(time.Now().UTC())

	if fields.TenantID != nil {
		updateBuilder.SetTenantID(*fields.TenantID)
	}
	if fields.ProviderName != nil {
		updateBuilder.SetProviderName(*fields.ProviderName)
	}
	if fields.ProviderType != nil {
		updateBuilder.SetProviderType(*fields.ProviderType)
	}
	if fields.CredentialID != nil {
		if *fields.CredentialID == "null" {
			updateBuilder.ClearCredentialID()
		} else {
			updateBuilder.SetCredentialID(uuid.MustParse(*fields.CredentialID))
		}
	}

	_, err = updateBuilder.Save(ctx)
	return err
}

func (b *providerRepo) DeleteWithTx(ctx context.Context, tx *dify_ent.Tx, selector *biz.ProviderSelector) error {
	predicates, err := b.buildSelector(ctx, selector)
	if err != nil {
		return err
	}

	_, err = tx.Provider.Delete().
		Where(predicates...).
		Exec(ctx)
	return err
}

func (b *providerRepo) ListWithoutPagination(ctx context.Context, selector *biz.ProviderSelector) ([]*biz.Provider, error) {
	predicates, err := b.buildSelector(ctx, selector)
	if err != nil {
		return nil, err
	}

	providers, err := b.data.difyClient.Provider.Query().
		Where(predicates...).
		All(ctx)
	if err != nil {
		return nil, err
	}
	return convertProvidersToBiz(providers), nil
}
