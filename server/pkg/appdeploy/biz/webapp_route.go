package biz

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
)

type WebAppRouteUsecase struct {
	access *WebAppAccessUsecase
	routes DeploymentRouteProjector
	issuer *FileGrantIssuer
	logger *slog.Logger
}

type WebAppRouteUsecaseParams struct {
	Access *WebAppAccessUsecase
	Routes DeploymentRouteProjector
	Issuer *FileGrantIssuer
	Logger *slog.Logger
}

func NewWebAppRouteUsecase(params WebAppRouteUsecaseParams) *WebAppRouteUsecase {
	return &WebAppRouteUsecase{
		access: params.Access,
		routes: params.Routes,
		issuer: params.Issuer,
		logger: params.Logger,
	}
}

func (uc *WebAppRouteUsecase) Resolve(
	ctx context.Context,
	appCode string,
	passport string,
) (apprunnerroute.WebAppResolution, error) {
	access, err := uc.access.Authorize(ctx, appCode, passport)
	if errors.Is(err, ErrEnvironmentWebAppSettingNotFound) {
		return apprunnerroute.WebAppResolution{Decision: apprunnerroute.WebAppNotFound}, nil
	}
	if err != nil {
		return apprunnerroute.WebAppResolution{}, err
	}
	if access.Decision != apprunnerroute.WebAppAllow {
		return apprunnerroute.WebAppResolution{Decision: access.Decision}, nil
	}

	projection, err := uc.routes.project(ctx, access.Setting.DeploymentRef())
	if err != nil {
		return apprunnerroute.WebAppResolution{}, err
	}
	resolution := apprunnerroute.WebAppResolution{
		Decision:     projection.webAppDecision(),
		Route:        projection.Route,
		UserID:       access.Claims.EndUserID.String(),
		UserFrom:     runtimeidentity.UserFromEndUser,
		UserAuthType: access.Claims.AuthType,
	}
	grant, err := uc.tryMintSessionFileGrant(ctx, access)
	if err != nil {
		uc.logger.WarnContext(ctx, "webapp route: serving without a session file grant",
			"app_id", access.Setting.AppID, "environment_id", access.Setting.EnvironmentID,
			"auth_type", access.Claims.AuthType, "err", err)
	} else {
		resolution.FileGrant = grant.Grant
		resolution.FileGrantExpiresAt = grant.ExpiresAt.Unix()
	}
	return resolution, nil
}

// tryMintSessionFileGrant is decoupled from route readiness: a rolling
// deployment or a not-yet-deployed app still gets a grant, since uploading a
// file never depends on app-runner being reachable. An error is the only "no
// grant" answer; it never returns (nil, nil).
func (uc *WebAppRouteUsecase) tryMintSessionFileGrant(ctx context.Context, access *WebAppAccess) (*FileGrant, error) {
	subject, err := access.subject()
	if err != nil {
		return nil, fmt.Errorf("webapp route: session grant subject: %w", err)
	}
	return uc.issuer.MintSessionGrant(ctx, SessionGrantCmd{
		TenantID:    access.Setting.TenantID,
		AppID:       access.Setting.AppID,
		Subject:     subject.encoded,
		IsAnonymous: subject.isAnonymous,
	})
}
