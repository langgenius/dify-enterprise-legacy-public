package service

import (
	"context"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
	"google.golang.org/protobuf/types/known/emptypb"
)

type TelemetryService struct {
	v1.UnimplementedPluginManagerTelemetryServer
	uc *biz.TelemetryUsecase
}

func NewTelemetryService(uc *biz.TelemetryUsecase) *TelemetryService {
	return &TelemetryService{uc: uc}
}

func (s *TelemetryService) Healthz(ctx context.Context, _ *emptypb.Empty) (*v1.HealthzReply, error) {
	hc, err := s.uc.Healthz(ctx)
	if hc.Healthy {
		return &v1.HealthzReply{
			Message: "health check pass",
			Status:  "health",
		}, err
	}
	return &v1.HealthzReply{}, biz.ErrHealthCheckFalse
}
