package biz

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
)

type RouteCache interface {
	SetRoute(ctx context.Context, token string, resolution apprunnerroute.APITokenResolution) error
	SetRouteIfAbsent(ctx context.Context, token string, resolution apprunnerroute.APITokenResolution) error
	RouteEpoch(ctx context.Context, ref DeploymentRef) (int64, error)
	AdvanceRouteEpoch(ctx context.Context, ref DeploymentRef, generation int64) error
	BumpRouteEpoch(ctx context.Context, ref DeploymentRef) error
	InvalidateRoute(ctx context.Context, token string) error
	InvalidateEntries(ctx context.Context, entries []string) error
	PutRevocation(ctx context.Context, id RouteRevocationID, tokens []string) ([]string, error)
	FindRevocation(ctx context.Context, id RouteRevocationID) ([]string, error)
	DeleteRevocation(ctx context.Context, id RouteRevocationID) error
}

type APITokenRouteUsecase struct {
	apiKeys     *APIKeyUsecase
	apiSettings EnvironmentAPISettingRepo
	deployments DeploymentRepo
	revisions   DeploymentRevisionRepo
	routes      DeploymentRouteProjector
	routeCache  RouteCache
	issuer      *FileGrantIssuer
	logger      *slog.Logger
}

type APITokenRouteUsecaseParams struct {
	APIKeys     *APIKeyUsecase
	APISettings EnvironmentAPISettingRepo
	Deployments DeploymentRepo
	Revisions   DeploymentRevisionRepo
	Routes      DeploymentRouteProjector
	RouteCache  RouteCache
	Issuer      *FileGrantIssuer
	Logger      *slog.Logger
}

func NewAPITokenRouteUsecase(params APITokenRouteUsecaseParams) *APITokenRouteUsecase {
	return &APITokenRouteUsecase{
		apiKeys:     params.APIKeys,
		apiSettings: params.APISettings,
		deployments: params.Deployments,
		revisions:   params.Revisions,
		routes:      params.Routes,
		routeCache:  params.RouteCache,
		issuer:      params.Issuer,
		logger:      params.Logger,
	}
}

// MintServiceAPIFileGrant exchanges an already-resolved route (the same trust
// gateway already extends to route caching) plus a per-request user for an
// upload grant: owner varies with user on every call, so unlike route
// resolution this can never sit behind the route cache.
func (uc *APITokenRouteUsecase) MintServiceAPIFileGrant(
	ctx context.Context,
	ref DeploymentRef,
	user string,
) (*FileGrant, error) {
	subject, err := newSubject(ref.EnvironmentID, RunPrincipal{Type: RunPrincipalServiceAPIUser, ServiceAPIUser: user})
	if err != nil {
		return nil, err
	}
	return uc.issuer.MintSessionGrant(ctx, SessionGrantCmd{
		TenantID: ref.TenantID,
		AppID:    ref.AppID,
		Subject:  subject.encoded,
	})
}

func (uc *APITokenRouteUsecase) RequireServiceAPIChatApp(ctx context.Context, ref DeploymentRef) error {
	deployment, err := uc.deployments.GetByRef(ctx, ref)
	if err != nil {
		return err
	}
	if deployment.ServingRevisionID == nil {
		return ErrRevisionNotFound
	}
	revision, err := uc.revisions.Get(ctx, *deployment.ServingRevisionID)
	if err != nil {
		return err
	}
	if revision.DeploymentID != deployment.ID || revision.Target == nil {
		return ErrRevisionNotFound
	}
	if revision.Target.Kind != appdeploy.KindChatflow {
		return ErrNotChatApp
	}
	return nil
}

func (uc *APITokenRouteUsecase) Resolve(ctx context.Context, token string) (apprunnerroute.APITokenResolution, error) {
	key, err := uc.apiKeys.Authenticate(ctx, token)
	if errors.Is(err, ErrAPIKeyNotFound) {
		uc.primeUnknownTokenRoute(ctx, token)
		return apprunnerroute.APITokenResolution{Decision: apprunnerroute.APITokenUnknown}, nil
	}
	if err != nil {
		return apprunnerroute.APITokenResolution{}, err
	}
	ref := DeploymentRef{TenantID: key.TenantID, AppID: key.AppID, EnvironmentID: key.EnvironmentID}
	primeRouteCache := true
	// The fence generation must be captured before any state read below: every
	// deployment invalidation bumps it after its writes, so a prime computed from
	// reads that predate the invalidation loses the conditional set instead of
	// resurrecting a pre-cutover route.
	routeEpoch, err := uc.routeCache.RouteEpoch(ctx, ref)
	if err != nil {
		uc.logger.WarnContext(ctx, "apitoken route resolve: route epoch read failed; skipping route cache prime",
			"api_key_id", key.ID, "app_id", key.AppID, "environment_id", key.EnvironmentID, "err", err)
		primeRouteCache = false
	}
	if err := uc.apiKeys.UpdateLastUsedAt(ctx, key.ID, timeNow()); err != nil {
		uc.logger.WarnContext(ctx, "apitoken route resolve: update api key last used time failed",
			"api_key_id", key.ID, "app_id", key.AppID, "environment_id", key.EnvironmentID, "err", err)
	}
	prime := func(resolution apprunnerroute.APITokenResolution) {
		if !primeRouteCache {
			return
		}
		uc.primeRouteCache(ctx, token, resolution)

		if _, err := uc.apiKeys.Get(ctx, key.ID); errors.Is(err, ErrAPIKeyNotFound) {
			uc.tombstoneRoute(ctx, token, resolution)
		}
	}
	setting, err := uc.apiSettings.Get(ctx, ref)
	if err != nil && !errors.Is(err, ErrEnvironmentAPISettingNotFound) {
		return apprunnerroute.APITokenResolution{}, err
	}
	if errors.Is(err, ErrEnvironmentAPISettingNotFound) || !setting.Enabled {
		resolution := apprunnerroute.APITokenResolution{
			Decision: apprunnerroute.APITokenDeveloperAPIDisabled,
			Route: &apprunnerroute.CachedRoute{
				EnvironmentID: key.EnvironmentID.String(),
				AppID:         key.AppID.String(),
				TenantID:      key.TenantID.String(),
			},
			RouteEpoch: routeEpoch,
		}
		prime(resolution)
		return resolution, nil
	}

	projection, err := uc.routes.project(ctx, ref)
	if err != nil {
		return apprunnerroute.APITokenResolution{}, err
	}
	resolution := apprunnerroute.APITokenResolution{
		Decision:    projection.decision(),
		Route:       projection.Route,
		RouteEpoch:  routeEpoch,
		CutoverDeny: projection.CutoverClosed,
	}

	prime(resolution)
	return resolution, nil
}

func (uc *APITokenRouteUsecase) InvalidateDeployment(ctx context.Context, ref DeploymentRef) {
	if err := uc.routeCache.BumpRouteEpoch(ctx, ref); err != nil {
		uc.logger.WarnContext(ctx, "apitoken route invalidate deployment: bump route epoch failed; stale route may be re-primed",
			"app_id", ref.AppID, "environment_id", ref.EnvironmentID, "err", err)
	}
	keys, err := uc.apiKeys.ListByDeployment(ctx, ref)
	if err != nil {
		uc.logger.WarnContext(ctx, "apitoken route invalidate deployment: list keys failed; route cache may stay stale",
			"app_id", ref.AppID, "environment_id", ref.EnvironmentID, "err", err)
		return
	}
	uc.apiKeys.InvalidateRoutesBestEffort(ctx, keys)
}

// InvalidateDeploymentStrict synchronously removes all cached routes for a deployment.
// It is intended for cutovers, where completing the mutation with a stale
// route would violate the cutover boundary. The route epoch is bumped
// before the routes are dropped so an in-flight Resolve fenced on the older
// generation cannot re-prime a route computed from pre-cutover reads.
func (uc *APITokenRouteUsecase) InvalidateDeploymentStrict(ctx context.Context, ref DeploymentRef) error {
	if err := uc.routeCache.BumpRouteEpoch(ctx, ref); err != nil {
		return fmt.Errorf("apitoken route invalidate deployment: bump route epoch: %w", err)
	}
	keys, err := uc.apiKeys.ListByDeployment(ctx, ref)
	if err != nil {
		return fmt.Errorf("apitoken route invalidate deployment: list keys: %w", err)
	}
	if err := uc.apiKeys.InvalidateRoutes(ctx, keys); err != nil {
		return fmt.Errorf("apitoken route invalidate deployment: %w", err)
	}
	return nil
}

func (uc *APITokenRouteUsecase) AdvanceRouteEpoch(ctx context.Context, ref DeploymentRef, generation int64) error {
	return uc.routeCache.AdvanceRouteEpoch(ctx, ref, generation)
}

func (uc *APITokenRouteUsecase) primeRouteCache(ctx context.Context, token string, resolution apprunnerroute.APITokenResolution) {
	if err := uc.routeCache.SetRoute(ctx, token, resolution); err != nil {
		uc.logger.WarnContext(ctx, "apitoken route prime: set route failed",
			"app_id", resolution.Route.AppID, "environment_id", resolution.Route.EnvironmentID, "err", err)
	}
}

// primeUnknownTokenRoute caches the rejection of a token that has no API key
// behind it. Without it the gateway has nothing to answer from and Dify's own
// API traffic, which now reaches the same edge, would query the api key table on
// every request. Creating a key invalidates its own route entry, so a probe
// recorded here can never outlive the token becoming valid. It never overwrites:
// this verdict may be a late arrival from before the key existed.
func (uc *APITokenRouteUsecase) primeUnknownTokenRoute(ctx context.Context, token string) {
	unknown := apprunnerroute.APITokenResolution{Decision: apprunnerroute.APITokenUnknown}
	if err := uc.routeCache.SetRouteIfAbsent(ctx, token, unknown); err != nil {
		uc.logger.WarnContext(ctx, "apitoken route prime: set unknown token route failed", "err", err)
	}
}

func (uc *APITokenRouteUsecase) tombstoneRoute(ctx context.Context, token string, resolution apprunnerroute.APITokenResolution) {
	tomb := resolution
	tomb.Decision = apprunnerroute.APITokenRevoked
	if err := uc.routeCache.SetRoute(ctx, token, tomb); err != nil {
		uc.logger.WarnContext(ctx, "apitoken route tombstone: set revoked route failed",
			"app_id", resolution.Route.AppID, "environment_id", resolution.Route.EnvironmentID, "err", err)
	}
}
