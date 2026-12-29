package service

import (
	"context"
	"fmt"
	"math"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/apis/license"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	appdeploybiz "github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	enterprisebiz "github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type LicenseService struct {
	v1.UnimplementedLicenseServer
	uc               *enterprisebiz.LicenseUsecase
	environmentQuery *appdeploybiz.EnvironmentQueryUsecase
}

func NewLicenseService(uc *enterprisebiz.LicenseUsecase, environmentQuery *appdeploybiz.EnvironmentQueryUsecase) *LicenseService {
	return &LicenseService{
		uc:               uc,
		environmentQuery: environmentQuery,
	}
}

func convertLicenseToV1(
	lic license.License,
	usedWorkspaceCount int,
	usedMemberCount int,
	seatQuota *enterprisebiz.ResourceQuota,
	allocatedEnvironmentCPU appdeploy.MilliCPU,
) (*v1.LicenseInfo, error) {
	if lic.UUID == uuid.Nil {
		return nil, nil
	}
	limits := lic.Limits
	if limits == nil {
		return nil, license.ErrAppRunnerEnvCPULimitAbsent
	}
	cpuLimitCores, err := license.AppRunnerEnvCPULimit(lic)
	if err != nil {
		return nil, err
	}
	cpuLimit, err := appdeploy.MilliCPUFromCores(cpuLimitCores)
	if err != nil {
		return nil, fmt.Errorf("convert app-runner environment CPU limit: %w", err)
	}
	usedMillicores, err := enterpriseCPUMillicoresToProto(allocatedEnvironmentCPU)
	if err != nil {
		return nil, err
	}
	limitMillicores, err := enterpriseCPUMillicoresToProto(cpuLimit)
	if err != nil {
		return nil, err
	}
	return &v1.LicenseInfo{
		Uuid:      lic.UUID.String(),
		ExpiredAt: timestamppb.New(lic.ExpireAt),
		ClusterId: lic.ClusterID,
		Product:   lic.Product,
		Limits: &v1.LimitFields{
			WorkspaceMembers: int32(limits.WorkspaceMembers),
			Workspaces: &v1.ResourceQuota{
				Used:  int32(usedWorkspaceCount),
				Limit: int32(limits.Workspaces),
			},
			LicensedSeats: &v1.ResourceQuota{
				Used:    int32(usedMemberCount),
				Limit:   int32(seatQuota.Limit),
				Enabled: seatQuota.Enabled,
			},
			EnvironmentCpuQuota: &v1.CPUResourceQuota{
				UsedMillicores:  usedMillicores,
				LimitMillicores: limitMillicores,
			},
		},
	}, nil
}

func enterpriseCPUMillicoresToProto(cpu appdeploy.MilliCPU) (int32, error) {
	if cpu < 0 || cpu > math.MaxInt32 {
		return 0, fmt.Errorf("app-runner environment CPU value %d exceeds the API range", cpu)
	}
	return int32(cpu), nil
}

func (l *LicenseService) GetLicense(ctx context.Context, _ *emptypb.Empty) (*v1.GetLicenseReply, error) {
	lic, err := l.uc.GetLicense(ctx)
	if err != nil {
		return nil, err
	}
	usedWorkspaceCount, err := l.uc.GetUsedWorkspaceCount(ctx)
	if err != nil {
		return nil, err
	}
	usedMemberCount, err := l.uc.GetUsedMemberCount(ctx)
	if err != nil {
		return nil, err
	}
	seatQuota, err := l.uc.GetLicensedSeatQuota(ctx)
	if err != nil {
		return nil, err
	}
	allocatedEnvironmentCPU, err := l.environmentQuery.AppRunnerEnvCPUAllocated(ctx)
	if err != nil {
		return nil, err
	}
	mapped, err := convertLicenseToV1(lic, usedWorkspaceCount, usedMemberCount, seatQuota, allocatedEnvironmentCPU)
	if err != nil {
		return nil, err
	}
	return &v1.GetLicenseReply{License: mapped}, nil
}

func (l *LicenseService) UpdateLicense(ctx context.Context, req *v1.UpdateLicenseReq) (*v1.UpdateLicenseReply, error) {
	err := l.uc.UpdateLicense(ctx, req.LicenseId)
	if err != nil {
		return nil, err
	}
	return &v1.UpdateLicenseReply{
		Message: "success",
	}, nil
}

func (l *LicenseService) UpdateOfflineLicense(ctx context.Context, req *v1.UpdateOfflineLicenseReq) (*v1.UpdateOfflineLicenseReply, error) {
	_, err := l.uc.UpdateOfflineLicense(ctx, req.OfflineCode)
	if err != nil {
		return nil, err
	}
	return &v1.UpdateOfflineLicenseReply{
		Message: "success",
	}, nil
}

func (l *LicenseService) GetLicenseStatus(ctx context.Context, _ *emptypb.Empty) (*v1.GetLicenseStatusReply, error) {
	s, err := l.uc.LicenseStatus(ctx)
	if err != nil {
		return nil, err
	}
	return &v1.GetLicenseStatusReply{
		Status: string(s.Status),
	}, nil
}
func (l *LicenseService) GetClusterInfo(ctx context.Context, _ *emptypb.Empty) (*v1.GetClusterInfoReply, error) {
	info, err := l.uc.ClusterInfo(ctx)
	if err != nil {
		return nil, err
	}
	return &v1.GetClusterInfoReply{
		ClusterId:  info.ClusterID,
		VerifyMode: info.VerifyMode,
		Mode:       info.ClusterMode,
	}, nil
}
