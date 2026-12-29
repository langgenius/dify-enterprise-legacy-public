package service

import (
	"context"
	stderrors "errors"
	"fmt"
	"strings"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

type ServiceAPIService struct {
	v1.UnimplementedServiceAPIServiceServer

	routes      *biz.APITokenRouteUsecase
	chats       *biz.ChatQueryUsecase
	variables   *biz.ConversationVariableUsecase
	files       *biz.ServiceAPIFileUsecase
	credentials PublicCredentialReader
}

var _ v1.ServiceAPIServiceServer = (*ServiceAPIService)(nil)

func NewServiceAPIService(
	routes *biz.APITokenRouteUsecase,
	chats *biz.ChatQueryUsecase,
	variables *biz.ConversationVariableUsecase,
	files *biz.ServiceAPIFileUsecase,
	credentials PublicCredentialReader,
) *ServiceAPIService {
	return &ServiceAPIService{
		routes:      routes,
		chats:       chats,
		variables:   variables,
		files:       files,
		credentials: credentials,
	}
}

func (s *ServiceAPIService) authenticate(ctx context.Context) (biz.DeploymentRef, error) {
	credentials, err := s.credentials.Credentials(ctx)
	if err != nil {
		return biz.DeploymentRef{}, genericInternalError(fmt.Errorf("read service api credentials: %w", err))
	}
	token := serviceAPIBearerToken(credentials.Authorization)
	if token == "" {
		return biz.DeploymentRef{}, serviceAPIUnauthorized()
	}
	resolution, err := s.routes.Resolve(ctx, token)
	if err != nil {
		return biz.DeploymentRef{}, mapError(err)
	}
	switch resolution.Decision {
	case apprunnerroute.APITokenAvailable:
	case apprunnerroute.APITokenUnknown, apprunnerroute.APITokenRevoked:
		return biz.DeploymentRef{}, serviceAPIUnauthorized()
	default:
		return biz.DeploymentRef{}, errors.BadRequest("app_unavailable", "App unavailable, please check your app configurations.")
	}
	ref, err := serviceAPIDeploymentRef(resolution.Route)
	if err != nil {
		return biz.DeploymentRef{}, genericInternalError(err)
	}
	return ref, nil
}

func (s *ServiceAPIService) authenticateChat(ctx context.Context) (biz.DeploymentRef, error) {
	ref, err := s.authenticate(ctx)
	if err != nil {
		return biz.DeploymentRef{}, err
	}
	if err := s.routes.RequireServiceAPIChatApp(ctx, ref); err != nil {
		if stderrors.Is(err, biz.ErrNotChatApp) {
			return biz.DeploymentRef{}, errors.BadRequest(
				"not_chat_app",
				"Please check if your app mode matches the right API route.",
			)
		}
		return biz.DeploymentRef{}, mapError(err)
	}
	return ref, nil
}

func serviceAPIBearerToken(authorization string) string {
	scheme, token, ok := strings.Cut(strings.TrimSpace(authorization), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	token = strings.TrimSpace(token)
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return ""
	}
	return token
}

func serviceAPIDeploymentRef(route *apprunnerroute.CachedRoute) (biz.DeploymentRef, error) {
	tenantID, err := uuid.Parse(route.TenantID)
	if err != nil {
		return biz.DeploymentRef{}, fmt.Errorf("parse service api route tenant id: %w", err)
	}
	appID, err := uuid.Parse(route.AppID)
	if err != nil {
		return biz.DeploymentRef{}, fmt.Errorf("parse service api route app id: %w", err)
	}
	environmentID, err := uuid.Parse(route.EnvironmentID)
	if err != nil {
		return biz.DeploymentRef{}, fmt.Errorf("parse service api route environment id: %w", err)
	}
	return biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: environmentID}, nil
}

func serviceAPIUnauthorized() error {
	return errors.Unauthorized("unauthorized", "Access token is invalid")
}
