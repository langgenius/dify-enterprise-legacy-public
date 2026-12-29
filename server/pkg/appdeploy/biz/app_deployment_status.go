package biz

import "github.com/langgenius/dify-enterprise/pkg/appdeploy"

type AppDeploymentStatus string

const (
	AppDeploymentStatusNone        AppDeploymentStatus = ""
	AppDeploymentStatusRunning     AppDeploymentStatus = "running"
	AppDeploymentStatusDeploying   AppDeploymentStatus = "deploying"
	AppDeploymentStatusUndeploying AppDeploymentStatus = "undeploying"
	AppDeploymentStatusFailed      AppDeploymentStatus = "failed"
	AppDeploymentStatusAbnormal    AppDeploymentStatus = "abnormal"
)

func ClassifyAppDeployment(
	instance appdeploy.InstanceState,
	latest *DeploymentOperation,
) AppDeploymentStatus {
	switch instance {
	case appdeploy.InstanceStateRunning:
		return AppDeploymentStatusRunning
	case appdeploy.InstanceStateStarting:
		return AppDeploymentStatusDeploying
	case appdeploy.InstanceStateStopping:
		return AppDeploymentStatusUndeploying
	case appdeploy.InstanceStateUndeployed:
		if latest.FailedDeploy() {
			return AppDeploymentStatusFailed
		}
		return AppDeploymentStatusNone
	default:
		return AppDeploymentStatusAbnormal
	}
}

// Released is running whatever the channel switches say; those show under access.
func ClassifyBuiltInDeployment(released bool) AppDeploymentStatus {
	if released {
		return AppDeploymentStatusRunning
	}
	return AppDeploymentStatusNone
}
