package service

import (
	"context"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

type WebAppRouteService struct {
	v1.UnimplementedWebAppRouteServiceServer

	routes *biz.WebAppRouteUsecase
}

var _ v1.WebAppRouteServiceServer = (*WebAppRouteService)(nil)

func NewWebAppRouteService(routes *biz.WebAppRouteUsecase) *WebAppRouteService {
	return &WebAppRouteService{routes: routes}
}

func (s *WebAppRouteService) ResolveWebAppRoute(ctx context.Context, req *v1.ResolveWebAppRouteRequest) (*v1.ResolveWebAppRouteResponse, error) {
	resolution, err := s.routes.Resolve(ctx, req.GetAppCode(), req.GetPassport())
	if err != nil {
		return nil, mapError(err)
	}
	return resolution.ToResolveResponse(), nil
}
