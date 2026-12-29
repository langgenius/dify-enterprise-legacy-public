package service

import (
	"context"

	"google.golang.org/protobuf/types/known/emptypb"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway/v1"
)

// SandboxHealthService implements the health check endpoint.
type SandboxHealthService struct {
	v1.UnimplementedSandboxHealthServiceServer
}

func NewSandboxHealthService() *SandboxHealthService {
	return &SandboxHealthService{}
}

func (s *SandboxHealthService) Healthz(_ context.Context, _ *emptypb.Empty) (*v1.HealthzReply, error) {
	return &v1.HealthzReply{Status: "ok"}, nil
}
