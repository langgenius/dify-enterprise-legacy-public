package service

import (
	"context"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	"google.golang.org/protobuf/types/known/emptypb"
)

type TelemetryService struct {
	v1.UnimplementedEnterpriseTelemetryServer
}

func NewTelemetryService() *TelemetryService {
	return &TelemetryService{}
}

func (s *TelemetryService) Healthz(ctx context.Context, _ *emptypb.Empty) (*v1.HealthzReply, error) {
	return &v1.HealthzReply{
		Message: "health check pass",
		Status:  "health",
	}, nil
}
