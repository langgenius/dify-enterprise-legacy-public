package service

import (
	"math"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestCPUMillicoresToProto(t *testing.T) {
	got, err := cpuMillicoresToProto(1125)
	require.NoError(t, err)
	require.Equal(t, int32(1125), got)

	_, err = cpuMillicoresToProto(-1)
	require.Error(t, err)
	_, err = cpuMillicoresToProto(appdeploy.MilliCPU(math.MaxInt32) + 1)
	require.Error(t, err)
}

func TestCPUValuesToProtoUseMillicores(t *testing.T) {
	environment, err := environmentToProto(&biz.Environment{CPUPool: 1125})
	require.NoError(t, err)
	require.Equal(t, int32(1125), environment.CpuPoolMillicores)

	usage, err := poolUsageToProto(biz.EnvironmentPoolUsage{OccupiedCPU: 750})
	require.NoError(t, err)
	require.Equal(t, int32(750), usage.OccupiedCpuMillicores)

	composition, err := poolCompositionToProto(biz.EnvironmentPoolComposition{
		TopApps: []biz.EnvironmentPoolShare{{
			AppID:       uuid.New(),
			IsolatedCPU: 250,
		}},
		OtherCPU: 500,
	})
	require.NoError(t, err)
	require.Equal(t, int32(250), composition.TopApps[0].IsolatedCpuMillicores)
	require.Equal(t, int32(500), composition.OtherCpuMillicores)

	deployedApp, err := environmentDeployedAppToProto(&biz.EnvironmentDeployedApp{
		Deployment: &biz.Deployment{
			ID:          uuid.New(),
			TenantID:    uuid.New(),
			AppID:       uuid.New(),
			IsolatedCPU: 375,
		},
	}, appdeploy.EnvironmentModeIsolated, dashboardWorkflowVersionCatalog{})
	require.NoError(t, err)
	require.Equal(t, int32(375), deployedApp.Sizing.IsolatedCpuMillicores)
}
