package biz

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

func failedDeploy() *DeploymentOperation {
	return &DeploymentOperation{
		Type:   DeploymentOperationTypeDeploy,
		Status: DeploymentOperationStatusFailed,
	}
}

func TestClassifyAppDeploymentDecisionTable(t *testing.T) {
	tests := []struct {
		name     string
		instance appdeploy.InstanceState
		latest   *DeploymentOperation
		want     AppDeploymentStatus
	}{
		{name: "serving", instance: appdeploy.InstanceStateRunning, want: AppDeploymentStatusRunning},
		{name: "starting", instance: appdeploy.InstanceStateStarting, want: AppDeploymentStatusDeploying},
		{name: "stopping", instance: appdeploy.InstanceStateStopping, want: AppDeploymentStatusUndeploying},
		{
			name:     "nothing serves and the latest deploy failed",
			instance: appdeploy.InstanceStateUndeployed,
			latest:   failedDeploy(),
			want:     AppDeploymentStatusFailed,
		},
		{name: "runner reported a failure", instance: appdeploy.InstanceStateError, want: AppDeploymentStatusAbnormal},
		{name: "runner went quiet", instance: appdeploy.InstanceStateUnknown, want: AppDeploymentStatusAbnormal},
		{name: "no instance state at all", instance: "", want: AppDeploymentStatusAbnormal},
		{name: "never deployed", instance: appdeploy.InstanceStateUndeployed, want: AppDeploymentStatusNone},
		{
			name:     "undeployed after serving",
			instance: appdeploy.InstanceStateUndeployed,
			latest: &DeploymentOperation{
				Type:   DeploymentOperationTypeUndeploy,
				Status: DeploymentOperationStatusSucceeded,
			},
			want: AppDeploymentStatusNone,
		},
		{
			name:     "a failed undeploy leaves nothing to call failed",
			instance: appdeploy.InstanceStateUndeployed,
			latest: &DeploymentOperation{
				Type:   DeploymentOperationTypeUndeploy,
				Status: DeploymentOperationStatusFailed,
			},
			want: AppDeploymentStatusNone,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, ClassifyAppDeployment(tt.instance, tt.latest))
		})
	}
}

func TestClassifyAppDeploymentFromTheServingSlot(t *testing.T) {
	t.Run("a failed upgrade keeps the old version running", func(t *testing.T) {
		projection := withInstance(func(p *instanceProjection) {
			p.ActiveOperation = failedDeploy()
		})
		require.Equal(t, AppDeploymentStatusRunning, ClassifyAppDeployment(projection.state(), failedDeploy()))
	})

	t.Run("a failed first deploy has nothing to serve", func(t *testing.T) {
		projection := withInstance(func(p *instanceProjection) {
			p.Control.ServingRevisionID = nil
			p.ActiveOperation = failedDeploy()
		})
		require.Equal(t, AppDeploymentStatusFailed, ClassifyAppDeployment(projection.state(), failedDeploy()))
	})
}

func TestClassifyBuiltInDeploymentFollowsTheRelease(t *testing.T) {
	require.Equal(t, AppDeploymentStatusRunning, ClassifyBuiltInDeployment(true))
	require.Equal(t, AppDeploymentStatusNone, ClassifyBuiltInDeployment(false))
}
