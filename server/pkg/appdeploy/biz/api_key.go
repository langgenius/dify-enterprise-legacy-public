package biz

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/data"
)

type RouteRevocationID string

const (
	maxAPIKeysPerEnvironment      = 10
	apiKeyRevocationIDPrefix      = "api-key:"
	environmentRevocationIDPrefix = "environment:"

	apiTokenAlphabet     = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	apiTokenRandomLength = 24
)

type APIKey struct {
	ID            uuid.UUID
	TenantID      uuid.UUID
	AppID         uuid.UUID
	EnvironmentID uuid.UUID
	Name          string
	Token         string
	LastUsedAt    *time.Time
	CreatedBy     uuid.UUID
	CreatedAt     time.Time
}

type APIKeyRepo interface {
	data.AttachableTransactionalRepository[APIKeyTxRepo]

	Get(ctx context.Context, id uuid.UUID) (*APIKey, error)
	GetByRef(ctx context.Context, ref DeploymentRef, id uuid.UUID) (*APIKey, error)

	FindByToken(ctx context.Context, token string) (*APIKey, error)
	ListByDeployment(ctx context.Context, ref DeploymentRef) ([]*APIKey, error)
	ListByEnvironment(ctx context.Context, environmentID uuid.UUID) ([]*APIKey, error)
	ListTokensByApp(ctx context.Context, tenantID, appID uuid.UUID) ([]string, error)
	ListTokensByTenant(ctx context.Context, tenantID uuid.UUID) ([]string, error)
	UpdateLastUsedAt(ctx context.Context, id uuid.UUID, lastUsedAt time.Time) error

	DeleteByRef(ctx context.Context, ref DeploymentRef, id uuid.UUID) error
	DeleteByEnvironment(ctx context.Context, environmentID uuid.UUID) error
}

type APIKeyTxRepo interface {
	Create(ctx context.Context, k *APIKey) error
	CountByDeployment(ctx context.Context, ref DeploymentRef) (int, error)
}

type CreateAPIKeyCmd struct {
	Ref       DeploymentRef
	Name      string
	CreatedBy uuid.UUID
}

type DeleteAPIKeyCmd struct {
	Ref      DeploymentRef
	APIKeyID uuid.UUID
}

type APIKeyUsecase struct {
	repo         APIKeyRepo
	environments EnvironmentRepo
	routeCache   RouteCache
	logger       *slog.Logger
}

func NewAPIKeyUsecase(repo APIKeyRepo, environments EnvironmentRepo, routeCache RouteCache, logger *slog.Logger) *APIKeyUsecase {
	return &APIKeyUsecase{repo: repo, environments: environments, routeCache: routeCache, logger: logger}
}

func (uc *APIKeyUsecase) Create(ctx context.Context, cmd CreateAPIKeyCmd) (*APIKey, error) {
	token, err := newAPIToken()
	if err != nil {
		return nil, err
	}
	k := &APIKey{
		ID:            uuid.New(),
		TenantID:      cmd.Ref.TenantID,
		AppID:         cmd.Ref.AppID,
		EnvironmentID: cmd.Ref.EnvironmentID,
		Name:          cmd.Name,
		Token:         token,
		CreatedBy:     cmd.CreatedBy,
		CreatedAt:     timeNow(),
	}
	if err := data.WithTx2(ctx, uc.environments, uc.repo, func(
		ctx context.Context,
		environments EnvironmentTxRepo,
		keys APIKeyTxRepo,
	) error {
		environment, err := environments.GetForUpdate(ctx, cmd.Ref.EnvironmentID)
		if err != nil {
			return err
		}
		if environment.Status == appdeploy.EnvironmentStatusDeleting {
			return ErrEnvironmentNotFound
		}
		count, err := keys.CountByDeployment(ctx, cmd.Ref)
		if err != nil {
			return err
		}
		if count >= maxAPIKeysPerEnvironment {
			return ErrAPIKeyLimitExceeded
		}
		return keys.Create(ctx, k)
	}); err != nil {
		return nil, err
	}
	_ = uc.routeCache.InvalidateRoute(ctx, token)
	return k, nil
}

func (uc *APIKeyUsecase) Get(ctx context.Context, id uuid.UUID) (*APIKey, error) {
	return uc.repo.Get(ctx, id)
}

func (uc *APIKeyUsecase) ListByDeployment(ctx context.Context, ref DeploymentRef) ([]*APIKey, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	return uc.repo.ListByDeployment(ctx, ref)
}

func (uc *APIKeyUsecase) UpdateLastUsedAt(ctx context.Context, id uuid.UUID, lastUsedAt time.Time) error {
	return uc.repo.UpdateLastUsedAt(ctx, id, lastUsedAt)
}

func (uc *APIKeyUsecase) Delete(ctx context.Context, cmd DeleteAPIKeyCmd) error {
	revocationID := apiKeyRevocationID(cmd)
	key, err := uc.repo.GetByRef(ctx, cmd.Ref, cmd.APIKeyID)
	if errors.Is(err, ErrAPIKeyScopeMismatch) {
		return err
	}
	if errors.Is(err, ErrAPIKeyNotFound) {
		return uc.resumeRevocation(ctx, revocationID)
	}
	if err != nil {
		return err
	}
	return uc.revokeRoutes(ctx, revocationID, []*APIKey{key}, func(ctx context.Context) error {
		if err := uc.repo.DeleteByRef(ctx, cmd.Ref, cmd.APIKeyID); err != nil && !errors.Is(err, ErrAPIKeyNotFound) {
			return err
		}
		return nil
	})
}

func (uc *APIKeyUsecase) DeleteByEnvironment(ctx context.Context, environmentID uuid.UUID) error {
	revocationID := RouteRevocationID(environmentRevocationIDPrefix + environmentID.String())
	keys, err := uc.repo.ListByEnvironment(ctx, environmentID)
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		return uc.resumeRevocation(ctx, revocationID)
	}
	return uc.revokeRoutes(ctx, revocationID, keys, func(ctx context.Context) error {
		return uc.repo.DeleteByEnvironment(ctx, environmentID)
	})
}

// revokeRoutes writes the ledger entry before invalidating anything, so a crash
// between the invalidation and the row delete leaves a record a later call can
// resume from once the rows are gone.
func (uc *APIKeyUsecase) revokeRoutes(
	ctx context.Context,
	id RouteRevocationID,
	keys []*APIKey,
	deleteRows func(context.Context) error,
) error {
	entries, err := uc.routeCache.PutRevocation(ctx, id, apiKeyTokens(keys))
	if err != nil {
		return err
	}
	if err := uc.InvalidateRoutes(ctx, keys); err != nil {
		return err
	}
	if err := deleteRows(ctx); err != nil {
		return err
	}
	return uc.completeRouteRevocation(ctx, id, entries)
}

func (uc *APIKeyUsecase) resumeRevocation(ctx context.Context, id RouteRevocationID) error {
	entries, err := uc.routeCache.FindRevocation(ctx, id)
	if err != nil {
		return err
	}
	return uc.completeRouteRevocation(ctx, id, entries)
}

func (uc *APIKeyUsecase) InvalidateEnvironmentRoutes(ctx context.Context, environmentID uuid.UUID) error {
	keys, err := uc.repo.ListByEnvironment(ctx, environmentID)
	if err != nil {
		return err
	}
	return uc.InvalidateRoutes(ctx, keys)
}

func (uc *APIKeyUsecase) InvalidateRoutes(ctx context.Context, keys []*APIKey) error {
	for _, key := range keys {
		if err := uc.routeCache.InvalidateRoute(ctx, key.Token); err != nil {
			return err
		}
	}
	return nil
}

// InvalidateRoutesBestEffort logs invalidation failures rather than returning
// them, so a partial cache flush still leaves operators a stale-route signal.
func (uc *APIKeyUsecase) InvalidateRoutesBestEffort(ctx context.Context, keys []*APIKey) {
	for _, key := range keys {
		if err := uc.routeCache.InvalidateRoute(ctx, key.Token); err != nil {
			uc.logger.WarnContext(ctx, "apitoken route invalidate: invalidate route failed",
				"api_key_id", key.ID, "err", err)
		}
	}
}

func (uc *APIKeyUsecase) InvalidateRoutesByApp(ctx context.Context, tenantID, appID uuid.UUID) error {
	tokens, err := uc.repo.ListTokensByApp(ctx, tenantID, appID)
	if err != nil {
		return err
	}
	return uc.invalidateTokenRoutes(ctx, tokens)
}

func (uc *APIKeyUsecase) InvalidateRoutesByTenant(ctx context.Context, tenantID uuid.UUID) error {
	tokens, err := uc.repo.ListTokensByTenant(ctx, tenantID)
	if err != nil {
		return err
	}
	return uc.invalidateTokenRoutes(ctx, tokens)
}

func (uc *APIKeyUsecase) Authenticate(ctx context.Context, token string) (*APIKey, error) {
	if strings.TrimSpace(token) == "" {
		return nil, ErrAPIKeyNotFound
	}
	return uc.repo.FindByToken(ctx, token)
}

// newAPIToken mirrors Dify's ApiToken.generate_api_key: the "app-" prefix plus
// 24 characters drawn uniformly from letters and digits.
func newAPIToken() (string, error) {
	out := make([]byte, apiTokenRandomLength)
	alphabetLen := big.NewInt(int64(len(apiTokenAlphabet)))
	for i := range out {
		idx, err := rand.Int(rand.Reader, alphabetLen)
		if err != nil {
			return "", err
		}
		out[i] = apiTokenAlphabet[idx.Int64()]
	}
	return apprunnerroute.APITokenPrefix + string(out), nil
}

func (uc *APIKeyUsecase) invalidateTokenRoutes(ctx context.Context, tokens []string) error {
	for _, token := range tokens {
		if err := uc.routeCache.InvalidateRoute(ctx, token); err != nil {
			return err
		}
	}
	return nil
}

func (uc *APIKeyUsecase) completeRouteRevocation(
	ctx context.Context,
	id RouteRevocationID,
	entries []string,
) error {
	if entries == nil {
		return nil
	}
	if err := uc.routeCache.InvalidateEntries(ctx, entries); err != nil {
		return err
	}
	return uc.routeCache.DeleteRevocation(ctx, id)
}

func apiKeyTokens(keys []*APIKey) []string {
	tokens := make([]string, 0, len(keys))
	for _, key := range keys {
		tokens = append(tokens, key.Token)
	}
	return tokens
}

func apiKeyRevocationID(cmd DeleteAPIKeyCmd) RouteRevocationID {
	return RouteRevocationID(fmt.Sprintf(
		"%s%s:%s:%s:%s",
		apiKeyRevocationIDPrefix,
		cmd.Ref.TenantID,
		cmd.Ref.AppID,
		cmd.Ref.EnvironmentID,
		cmd.APIKeyID,
	))
}
