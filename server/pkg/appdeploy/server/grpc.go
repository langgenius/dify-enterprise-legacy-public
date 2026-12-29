package server

import (
	googlegrpc "google.golang.org/grpc"

	"github.com/go-kratos/kratos/v3/transport/grpc"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
)

type grpcService struct {
	desc *googlegrpc.ServiceDesc
	impl any
}

// grpcServices lists every appdeploy service exposed on the enterprise gRPC
// listener. The gRPC middleware chain only enforces the Dify-console realm and
// the control-token realm, so only services in those realms may appear here;
// dashboard- and inner-secret-realm services stay HTTP-only because their auth
// middleware exists only on the HTTP router. Pinned by
// TestAppDeployGRPCExposureMatchesEnforcedRealms.
func (r *Registrar) grpcServices() []grpcService {
	return []grpcService{
		{&v1.ConsoleDeploymentService_ServiceDesc, r.consoleDeployment},
		{&v1.ConsoleAccessService_ServiceDesc, r.consoleAccess},
		{&v1.RunnerControlService_ServiceDesc, r.runnerControl},
	}
}

func (r *Registrar) RegisterGRPC(srv *grpc.Server) {
	for _, s := range r.grpcServices() {
		srv.RegisterService(s.desc, s.impl)
	}
}
