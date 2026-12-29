package service

import (
	"context"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

type APITokenRouteService struct {
	v1.UnimplementedApiTokenRouteServiceServer

	routes *biz.APITokenRouteUsecase
}

var _ v1.ApiTokenRouteServiceServer = (*APITokenRouteService)(nil)

func NewAPITokenRouteService(routes *biz.APITokenRouteUsecase) *APITokenRouteService {
	return &APITokenRouteService{routes: routes}
}

func (s *APITokenRouteService) ResolveApiTokenRoute(ctx context.Context, req *v1.ResolveApiTokenRouteRequest) (*v1.ResolveApiTokenRouteResponse, error) {
	resolution, err := s.routes.Resolve(ctx, req.GetToken())
	if err != nil {
		return nil, mapError(err)
	}
	return resolution.ToResolveResponse(), nil
}

func (s *APITokenRouteService) MintServiceApiFileGrant(
	ctx context.Context,
	req *v1.MintServiceApiFileGrantRequest,
) (*v1.MintServiceApiFileGrantResponse, error) {
	tenantID, err := parseUUID(req.GetTenantId(), v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String())
	if err != nil {
		return nil, err
	}
	appID, err := parseUUID(req.GetAppId(), v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String())
	if err != nil {
		return nil, err
	}
	environmentID, err := parseUUID(req.GetEnvironmentId(), v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String())
	if err != nil {
		return nil, err
	}
	grant, err := s.routes.MintServiceAPIFileGrant(ctx, biz.DeploymentRef{
		TenantID:      tenantID,
		AppID:         appID,
		EnvironmentID: environmentID,
	}, req.GetUser())
	if err != nil {
		return nil, mapError(err)
	}
	return &v1.MintServiceApiFileGrantResponse{
		Grant:     grant.Grant,
		ExpiresAt: grant.ExpiresAt.Unix(),
	}, nil
}
