package main

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	appdeployservice "github.com/langgenius/dify-enterprise/pkg/appdeploy/service"
)

func TestProvideAppDeployRuntimePolicy(t *testing.T) {
	t.Run("uses configured seconds and steps", func(t *testing.T) {
		policy, err := provideAppDeployRuntimePolicy(&conf.Server{AppDeploy: &conf.Server_AppDeploy{
			WorkflowMaxExecutionTimeSec: 1200,
			WorkflowMaxExecutionSteps:   12,
		}})

		require.NoError(t, err)
		require.Equal(t, 20*time.Minute, policy.WorkflowMaxExecutionTime)
		require.Equal(t, int64(12), policy.WorkflowMaxExecutionSteps)
	})

	t.Run("rejects zero", func(t *testing.T) {
		_, err := provideAppDeployRuntimePolicy(&conf.Server{AppDeploy: &conf.Server_AppDeploy{}})

		require.Error(t, err)
	})

	t.Run("rejects zero steps", func(t *testing.T) {
		_, err := provideAppDeployRuntimePolicy(&conf.Server{AppDeploy: &conf.Server_AppDeploy{
			WorkflowMaxExecutionTimeSec: 1200,
		}})

		require.Error(t, err)
	})

	t.Run("rejects above maximum", func(t *testing.T) {
		_, err := provideAppDeployRuntimePolicy(&conf.Server{AppDeploy: &conf.Server_AppDeploy{
			WorkflowMaxExecutionTimeSec: int32((appdeploy.MaxWorkflowExecutionTime + time.Second) / time.Second),
			WorkflowMaxExecutionSteps:   12,
		}})

		require.Error(t, err)
	})
}

func TestProvideWebAppUploadLimits(t *testing.T) {
	names := []string{
		"UPLOAD_FILE_SIZE_LIMIT",
		"UPLOAD_IMAGE_FILE_SIZE_LIMIT",
		"UPLOAD_AUDIO_FILE_SIZE_LIMIT",
		"UPLOAD_VIDEO_FILE_SIZE_LIMIT",
		"WORKFLOW_FILE_UPLOAD_LIMIT",
	}

	t.Run("unset falls back to the Dify defaults", func(t *testing.T) {
		for _, name := range names {
			t.Setenv(name, "")
		}

		limits, err := provideWebAppUploadLimits()

		require.NoError(t, err)
		require.Equal(t, appdeployservice.WebAppUploadLimits{
			FileSizeLimit:           15,
			ImageFileSizeLimit:      10,
			AudioFileSizeLimit:      50,
			VideoFileSizeLimit:      100,
			WorkflowFileUploadLimit: 10,
		}, limits)
	})

	t.Run("environment overrides every limit", func(t *testing.T) {
		for i, name := range names {
			t.Setenv(name, strconv.Itoa(i+1))
		}

		limits, err := provideWebAppUploadLimits()

		require.NoError(t, err)
		require.Equal(t, appdeployservice.WebAppUploadLimits{
			FileSizeLimit:           1,
			ImageFileSizeLimit:      2,
			AudioFileSizeLimit:      3,
			VideoFileSizeLimit:      4,
			WorkflowFileUploadLimit: 5,
		}, limits)
	})

	t.Run("rejects a non-numeric limit", func(t *testing.T) {
		for _, name := range names {
			t.Setenv(name, "")
		}
		t.Setenv("UPLOAD_AUDIO_FILE_SIZE_LIMIT", "not-a-number")

		_, err := provideWebAppUploadLimits()

		require.ErrorContains(t, err, "UPLOAD_AUDIO_FILE_SIZE_LIMIT")
	})

	t.Run("rejects a negative limit", func(t *testing.T) {
		for _, name := range names {
			t.Setenv(name, "")
		}
		t.Setenv("UPLOAD_IMAGE_FILE_SIZE_LIMIT", "-1")

		_, err := provideWebAppUploadLimits()

		require.ErrorContains(t, err, "UPLOAD_IMAGE_FILE_SIZE_LIMIT")
	})

	t.Run("reports every invalid limit at once", func(t *testing.T) {
		for _, name := range names {
			t.Setenv(name, "nope")
		}

		_, err := provideWebAppUploadLimits()

		require.Error(t, err)
		for _, name := range names {
			require.ErrorContains(t, err, name)
		}
	})
}

func TestProvideAppDeployEnvironmentPlacement(t *testing.T) {
	t.Run("external outside Kubernetes", func(t *testing.T) {
		t.Setenv("KUBERNETES_SERVICE_HOST", "")
		t.Setenv("USE_OTHER_CLUSTER", "")

		placement, err := provideAppDeployEnvironmentPlacement(&conf.Server{})

		require.NoError(t, err)
		require.Equal(t, appdeploy.EnvironmentBackendExternal, placement.Backend)
		require.Empty(t, placement.Namespace)
	})

	t.Run("external when another cluster is configured", func(t *testing.T) {
		t.Setenv("KUBERNETES_SERVICE_HOST", "10.0.0.1")
		t.Setenv("USE_OTHER_CLUSTER", "true")

		placement, err := provideAppDeployEnvironmentPlacement(&conf.Server{})

		require.NoError(t, err)
		require.Equal(t, appdeploy.EnvironmentBackendExternal, placement.Backend)
	})

	t.Run("Kubernetes in cluster uses the pod namespace", func(t *testing.T) {
		t.Setenv("KUBERNETES_SERVICE_HOST", "10.0.0.1")
		t.Setenv("USE_OTHER_CLUSTER", "")
		t.Setenv("POD_NAMESPACE", "enterprise")

		placement, err := provideAppDeployEnvironmentPlacement(&conf.Server{})

		require.NoError(t, err)
		require.Equal(t, appdeploy.EnvironmentBackendKubernetes, placement.Backend)
		require.Equal(t, "enterprise", placement.Namespace)
		require.False(t, placement.ArbitraryNamespaceEnabled)
	})

	t.Run("Kubernetes enables custom namespaces from config", func(t *testing.T) {
		t.Setenv("KUBERNETES_SERVICE_HOST", "10.0.0.1")
		t.Setenv("USE_OTHER_CLUSTER", "")
		t.Setenv("POD_NAMESPACE", "enterprise")

		placement, err := provideAppDeployEnvironmentPlacement(&conf.Server{
			AppDeploy: &conf.Server_AppDeploy{ClusterRoleEnabled: true},
		})

		require.NoError(t, err)
		require.True(t, placement.ArbitraryNamespaceEnabled)
	})

	t.Run("fails when the pod namespace is unavailable", func(t *testing.T) {
		t.Setenv("KUBERNETES_SERVICE_HOST", "10.0.0.1")
		t.Setenv("USE_OTHER_CLUSTER", "")
		t.Setenv("POD_NAMESPACE", "")

		_, err := provideAppDeployEnvironmentPlacement(&conf.Server{})

		require.Error(t, err)
	})
}
