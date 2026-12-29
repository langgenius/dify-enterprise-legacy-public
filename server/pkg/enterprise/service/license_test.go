package service

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/apis/license"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	appdeploybiz "github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	enterprisebiz "github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type emptyLicenseRepo struct{}

func (emptyLicenseRepo) FindRaw(context.Context, string) ([]byte, error) { return nil, nil }
func (emptyLicenseRepo) Update(context.Context, string, []byte) error    { return nil }

type workspaceCountRepo struct {
	enterprisebiz.AdminWorkspaceRepo
	count int
}

func (r workspaceCountRepo) CountAll(context.Context) (int, error) { return r.count, nil }

type memberCountRepo struct {
	enterprisebiz.AdminMemberRepo
	count int
}

func (r memberCountRepo) CountAll(context.Context) (int, error) { return r.count, nil }

type cpuAllocationEnvironmentRepo struct {
	appdeploybiz.EnvironmentRepo
	allocated appdeploy.MilliCPU
	err       error
	called    bool
}

func (r *cpuAllocationEnvironmentRepo) AppRunnerEnvCPUAllocated(context.Context) (appdeploy.MilliCPU, error) {
	r.called = true
	return r.allocated, r.err
}

func TestConvertLicenseToV1PreservesFractionalEnvironmentCPUAllocation(t *testing.T) {
	lic := license.License{
		UUID:      uuid.New(),
		ExpireAt:  time.Now().UTC(),
		ClusterID: "cluster",
		Product:   license.LICENSE_PRODUCT_STANDARD,
		Limits: &license.LimitFields{
			WorkspaceMembers: 10,
			Workspaces:       5,
			AppRunnerEnvCPUs: 8,
		},
	}

	converted, err := convertLicenseToV1(lic, 2, 4, &enterprisebiz.ResourceQuota{Limit: 12, Enabled: true}, 3750)

	require.NoError(t, err)
	require.NotNil(t, converted)
	quota := converted.GetLimits().GetEnvironmentCpuQuota()
	require.NotNil(t, quota)
	require.Equal(t, int32(3750), quota.GetUsedMillicores())
	require.Equal(t, int32(8000), quota.GetLimitMillicores())
}

func TestConvertLicenseToV1UsesDefaultEnvironmentCPUQuota(t *testing.T) {
	lic := license.License{UUID: uuid.New(), Limits: &license.LimitFields{}}
	converted, err := convertLicenseToV1(lic, 0, 0, &enterprisebiz.ResourceQuota{}, 0)
	require.NoError(t, err)
	require.Equal(t, int32(24_000), converted.GetLimits().GetEnvironmentCpuQuota().GetLimitMillicores())
}

func TestConvertLicenseToV1RejectsUnrepresentableCPUAllocation(t *testing.T) {
	lic := license.License{UUID: uuid.New(), Limits: &license.LimitFields{AppRunnerEnvCPUs: 1}}
	_, err := convertLicenseToV1(
		lic,
		0,
		0,
		&enterprisebiz.ResourceQuota{},
		appdeploy.MilliCPU(math.MaxInt32)+1,
	)
	require.Error(t, err)
}

func TestLicenseServiceGetLicenseReadsAppRunnerCPUAllocation(t *testing.T) {
	t.Setenv("DIFY_ENTERPRISE_FAKE_NID", "1")
	allocationRepo := &cpuAllocationEnvironmentRepo{allocated: 3750}
	environmentQuery := appdeploybiz.NewEnvironmentQueryUsecase(allocationRepo, appdeploybiz.EnvironmentPlacement{})
	licenseUsecase := enterprisebiz.NewLicenseUsecase(
		emptyLicenseRepo{},
		workspaceCountRepo{count: 2},
		nil,
		memberCountRepo{count: 4},
		slog.Default(),
		&conf.Server{Enterprise: &conf.Server_Enterprise{}},
	)
	service := NewLicenseService(licenseUsecase, environmentQuery)

	reply, err := service.GetLicense(t.Context(), nil)

	require.NoError(t, err)
	require.NotNil(t, reply)
	require.True(t, allocationRepo.called)
}

func TestLicenseServiceGetLicenseReturnsCPUAllocationError(t *testing.T) {
	t.Setenv("DIFY_ENTERPRISE_FAKE_NID", "1")
	wantErr := errors.New("read cpu allocation")
	allocationRepo := &cpuAllocationEnvironmentRepo{err: wantErr}
	environmentQuery := appdeploybiz.NewEnvironmentQueryUsecase(allocationRepo, appdeploybiz.EnvironmentPlacement{})
	licenseUsecase := enterprisebiz.NewLicenseUsecase(
		emptyLicenseRepo{},
		workspaceCountRepo{},
		nil,
		memberCountRepo{},
		slog.Default(),
		&conf.Server{Enterprise: &conf.Server_Enterprise{}},
	)
	service := NewLicenseService(licenseUsecase, environmentQuery)

	_, err := service.GetLicense(t.Context(), nil)

	require.ErrorIs(t, err, wantErr)
}
