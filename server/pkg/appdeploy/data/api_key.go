package data

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entapikey "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/apikey"
)

type apiKeyRepo struct {
	client      *enterprise_ent.Client
	transaction basedata.Transaction
}

var _ basedata.AttachableTransactionalRepository[biz.APIKeyTxRepo] = (*apiKeyRepo)(nil)

func NewAPIKeyRepo(enterpriseClient basedata.EnterpriseClient) biz.APIKeyRepo {
	return &apiKeyRepo{client: (*enterprise_ent.Client)(enterpriseClient)}
}

func (r *apiKeyRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.APIKeyTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("start api key transaction: %w", err)
	}
	return &apiKeyRepo{client: tx.Client(), transaction: tx}, nil
}

func (r *apiKeyRepo) GetTx() basedata.Transaction {
	return r.transaction
}

func (r *apiKeyRepo) Unwrap() biz.APIKeyTxRepo {
	return r
}

func (r *apiKeyRepo) AttachTx(tx basedata.Transaction) (basedata.AttachableTransactionalRepository[biz.APIKeyTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	return basedata.AttachEntTx(tx, func(entTx *enterprise_ent.Tx) biz.APIKeyTxRepo {
		return &apiKeyRepo{client: entTx.Client(), transaction: entTx}
	})
}

func (r *apiKeyRepo) Create(ctx context.Context, k *biz.APIKey) error {
	return createAPIKey(ctx, r.client.ApiKey.Create(), k)
}

func (r *apiKeyRepo) CountByDeployment(ctx context.Context, ref biz.DeploymentRef) (int, error) {
	count, err := r.client.ApiKey.Query().
		Where(
			entapikey.TenantID(ref.TenantID),
			entapikey.AppID(ref.AppID),
			entapikey.EnvironmentID(ref.EnvironmentID),
		).
		Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("count api keys by deployment: %w", err)
	}
	return count, nil
}

func createAPIKey(ctx context.Context, create *enterprise_ent.ApiKeyCreate, k *biz.APIKey) error {
	_, err := create.
		SetID(k.ID).
		SetTenantID(k.TenantID).
		SetAppID(k.AppID).
		SetEnvironmentID(k.EnvironmentID).
		SetName(k.Name).
		SetToken(k.Token).
		SetNillableLastUsedAt(k.LastUsedAt).
		SetCreatedBy(k.CreatedBy).
		SetCreatedAt(k.CreatedAt).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("create api key: %w", err)
	}
	return nil
}

func (r *apiKeyRepo) Get(ctx context.Context, id uuid.UUID) (*biz.APIKey, error) {
	row, err := r.client.ApiKey.Get(ctx, id)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrAPIKeyNotFound
		}
		return nil, fmt.Errorf("get api key: %w", err)
	}
	return toAPIKey(row), nil
}

func (r *apiKeyRepo) GetByRef(ctx context.Context, ref biz.DeploymentRef, id uuid.UUID) (*biz.APIKey, error) {
	row, err := r.client.ApiKey.Query().
		Where(
			entapikey.ID(id),
			entapikey.TenantID(ref.TenantID),
			entapikey.AppID(ref.AppID),
			entapikey.EnvironmentID(ref.EnvironmentID),
		).
		Only(ctx)
	if err == nil {
		return toAPIKey(row), nil
	}
	if !basedata.IsNotFound(err) {
		return nil, fmt.Errorf("get api key by ref: %w", err)
	}
	exists, err := r.client.ApiKey.Query().Where(entapikey.ID(id)).Exist(ctx)
	if err != nil {
		return nil, fmt.Errorf("check api key scope: %w", err)
	}
	if exists {
		return nil, biz.ErrAPIKeyScopeMismatch
	}
	return nil, biz.ErrAPIKeyNotFound
}

func (r *apiKeyRepo) FindByToken(ctx context.Context, token string) (*biz.APIKey, error) {
	row, err := r.client.ApiKey.Query().
		Where(entapikey.Token(token)).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrAPIKeyNotFound
		}
		return nil, fmt.Errorf("find api key by token: %w", err)
	}
	return toAPIKey(row), nil
}

func (r *apiKeyRepo) ListByDeployment(ctx context.Context, ref biz.DeploymentRef) ([]*biz.APIKey, error) {
	rows, err := r.client.ApiKey.Query().
		Where(
			entapikey.TenantID(ref.TenantID),
			entapikey.AppID(ref.AppID),
			entapikey.EnvironmentID(ref.EnvironmentID),
		).
		Order(enterprise_ent.Desc(entapikey.FieldCreatedAt), enterprise_ent.Desc(entapikey.FieldID)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list api keys by deployment: %w", err)
	}
	return toAPIKeys(rows), nil
}

func (r *apiKeyRepo) ListByEnvironment(ctx context.Context, environmentID uuid.UUID) ([]*biz.APIKey, error) {
	rows, err := r.client.ApiKey.Query().
		Where(entapikey.EnvironmentID(environmentID)).
		Order(enterprise_ent.Desc(entapikey.FieldCreatedAt), enterprise_ent.Desc(entapikey.FieldID)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list api keys by environment: %w", err)
	}
	return toAPIKeys(rows), nil
}

func (r *apiKeyRepo) ListTokensByApp(ctx context.Context, tenantID, appID uuid.UUID) ([]string, error) {
	tokens, err := r.client.ApiKey.Query().
		Where(entapikey.TenantID(tenantID), entapikey.AppID(appID)).
		Select(entapikey.FieldToken).
		Strings(ctx)
	if err != nil {
		return nil, fmt.Errorf("list app api tokens: %w", err)
	}
	return tokens, nil
}

func (r *apiKeyRepo) ListTokensByTenant(ctx context.Context, tenantID uuid.UUID) ([]string, error) {
	tokens, err := r.client.ApiKey.Query().
		Where(entapikey.TenantID(tenantID)).
		Select(entapikey.FieldToken).
		Strings(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tenant api tokens: %w", err)
	}
	return tokens, nil
}

func (r *apiKeyRepo) UpdateLastUsedAt(ctx context.Context, id uuid.UUID, lastUsedAt time.Time) error {
	n, err := r.client.ApiKey.Update().
		Where(entapikey.ID(id)).
		SetLastUsedAt(lastUsedAt.UTC()).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("update api key last used time: %w", err)
	}
	if n == 0 {
		return biz.ErrAPIKeyNotFound
	}
	return nil
}

func (r *apiKeyRepo) DeleteByRef(ctx context.Context, ref biz.DeploymentRef, id uuid.UUID) error {
	n, err := r.client.ApiKey.Delete().
		Where(
			entapikey.ID(id),
			entapikey.TenantID(ref.TenantID),
			entapikey.AppID(ref.AppID),
			entapikey.EnvironmentID(ref.EnvironmentID),
		).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("delete api key by ref: %w", err)
	}
	if n == 0 {
		return biz.ErrAPIKeyNotFound
	}
	return nil
}

func (r *apiKeyRepo) DeleteByEnvironment(ctx context.Context, environmentID uuid.UUID) error {
	if _, err := r.client.ApiKey.Delete().
		Where(entapikey.EnvironmentID(environmentID)).
		Exec(ctx); err != nil {
		return fmt.Errorf("delete api keys by environment: %w", err)
	}
	return nil
}

func toAPIKeys(rows []*enterprise_ent.ApiKey) []*biz.APIKey {
	items := make([]*biz.APIKey, 0, len(rows))
	for _, row := range rows {
		items = append(items, toAPIKey(row))
	}
	return items
}

func toAPIKey(row *enterprise_ent.ApiKey) *biz.APIKey {
	k := &biz.APIKey{
		ID:            row.ID,
		TenantID:      row.TenantID,
		AppID:         row.AppID,
		EnvironmentID: row.EnvironmentID,
		Name:          row.Name,
		Token:         row.Token,
		CreatedBy:     row.CreatedBy,
		CreatedAt:     row.CreatedAt.UTC(),
	}
	if row.LastUsedAt != nil {
		t := row.LastUsedAt.UTC()
		k.LastUsedAt = &t
	}
	return k
}
