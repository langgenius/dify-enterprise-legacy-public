package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerconfig"
	appdeploybiz "github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	appdeployk8s "github.com/langgenius/dify-enterprise/pkg/appdeploy/k8s"
	appdeployservice "github.com/langgenius/dify-enterprise/pkg/appdeploy/service"
	"github.com/langgenius/dify-enterprise/pkg/util/k8senv"
)

func provideDifyServiceAPIURL(c *conf.Server) appdeployservice.DifyServiceAPIURL {
	return appdeployservice.DifyServiceAPIURL(c.GetDify().GetServiceApiUrl())
}

func provideDifyWebAppURL(c *conf.Server) appdeployservice.DifyWebAppURL {
	return appdeployservice.DifyWebAppURL(c.GetDify().GetWebappUrl())
}

func provideDifyPublicFileURLSettings(c *conf.Server) appdeploydata.DifyPublicFileURLSettings {
	return appdeploydata.DifyPublicFileURLSettings{
		BaseURL:    c.GetDify().GetWebappApiUrl(),
		SigningKey: c.GetDify().GetSecretKey(),
	}
}

func provideAppRunnerControlSigningKey(c *conf.Server) appdeploybiz.AppRunnerControlSigningKey {
	return appdeploybiz.AppRunnerControlSigningKey(c.GetAppRunner().GetControlSigningKey())
}

func provideWebAppPassportSigningKey(c *conf.Server) (appdeploybiz.WebAppPassportSigningKey, error) {
	key := c.GetAppDeploy().GetWebappPassportSigningKey()
	if key == "" {
		return "", errors.New("webapp passport signing key is empty")
	}
	return appdeploybiz.WebAppPassportSigningKey(key), nil
}

func provideDifyWebAppLoginSigningKey(c *conf.Server) (appdeploybiz.DifyWebAppLoginSigningKey, error) {
	key := c.GetDify().GetSecretKey()
	if key == "" {
		return "", errors.New("dify webapp login signing key is empty")
	}
	return appdeploybiz.DifyWebAppLoginSigningKey(key), nil
}

func provideAppRunnerLogRetention(c *conf.Server) (appdeploybiz.AppRunnerLogRetention, error) {
	return appdeploybiz.NewAppRunnerLogRetention(int(c.GetAppRunnerLog().GetRetentionDays()))
}

func provideWebAppPassportTTL(c *conf.Server) (appdeploybiz.WebAppPassportTTL, error) {
	ttl := c.GetAppDeploy().GetWebappPassportTtl().AsDuration()
	if ttl <= 0 {
		return 0, errors.New("webapp passport ttl must be positive")
	}
	return appdeploybiz.WebAppPassportTTL(ttl), nil
}

func provideWebAppUploadLimits() (appdeployservice.WebAppUploadLimits, error) {
	fileSize, fileErr := uploadLimitFromEnv("UPLOAD_FILE_SIZE_LIMIT", 15)
	imageSize, imageErr := uploadLimitFromEnv("UPLOAD_IMAGE_FILE_SIZE_LIMIT", 10)
	audioSize, audioErr := uploadLimitFromEnv("UPLOAD_AUDIO_FILE_SIZE_LIMIT", 50)
	videoSize, videoErr := uploadLimitFromEnv("UPLOAD_VIDEO_FILE_SIZE_LIMIT", 100)
	workflowFiles, workflowErr := uploadLimitFromEnv("WORKFLOW_FILE_UPLOAD_LIMIT", 10)
	if err := errors.Join(fileErr, imageErr, audioErr, videoErr, workflowErr); err != nil {
		return appdeployservice.WebAppUploadLimits{}, err
	}
	return appdeployservice.WebAppUploadLimits{
		FileSizeLimit:           fileSize,
		ImageFileSizeLimit:      imageSize,
		AudioFileSizeLimit:      audioSize,
		VideoFileSizeLimit:      videoSize,
		WorkflowFileUploadLimit: workflowFiles,
	}, nil
}

func uploadLimitFromEnv(name string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", name, err)
	}
	if value < 0 {
		return 0, fmt.Errorf("%s must not be negative, got %d", name, value)
	}
	return value, nil
}

func provideAppRunnerControlEndpoint(c *conf.Server) appdeploybiz.AppRunnerControlEndpoint {
	return appdeploybiz.AppRunnerControlEndpoint(c.GetAppRunner().GetControlEndpoint())
}

func provideAppDeployInstanceStateThresholds(c *conf.Server) appdeploybiz.InstanceStateThresholds {
	appDeploy := c.GetAppDeploy()
	return appdeploybiz.InstanceStateThresholds{
		Stale:       appDeploy.GetInstanceStaleThreshold().AsDuration(),
		AckGrace:    appDeploy.GetInstanceAckGrace().AsDuration(),
		ReloadGrace: appDeploy.GetInstanceReloadGrace().AsDuration(),
	}
}

func provideAppDeployRuntimePolicy(c *conf.Server) (appdeploy.RuntimePolicy, error) {
	policy := appdeploy.RuntimePolicy{
		WorkflowMaxExecutionTime:  time.Duration(c.GetAppDeploy().GetWorkflowMaxExecutionTimeSec()) * time.Second,
		WorkflowMaxExecutionSteps: int64(c.GetAppDeploy().GetWorkflowMaxExecutionSteps()),
	}
	if err := policy.Validate(); err != nil {
		return appdeploy.RuntimePolicy{}, err
	}
	return policy, nil
}

// provideAppDeployEnvironmentPlacement reads the topology enterprise itself runs
// in, once, so nothing downstream has to probe the process environment per
// request. A pod that cannot name its own namespace could not provision the
// Kubernetes environments it would go on to accept, so it refuses to start.
func provideAppDeployEnvironmentPlacement(c *conf.Server) (appdeploybiz.EnvironmentPlacement, error) {
	if !k8senv.RunInK8sCluster() {
		return appdeploybiz.EnvironmentPlacement{Backend: appdeploy.EnvironmentBackendExternal}, nil
	}
	namespace := k8senv.PodNamespace()
	if namespace == "" {
		return appdeploybiz.EnvironmentPlacement{}, errors.New("enterprise pod namespace is not configured")
	}
	return appdeploybiz.EnvironmentPlacement{
		Backend:                   appdeploy.EnvironmentBackendKubernetes,
		Namespace:                 namespace,
		ArbitraryNamespaceEnabled: c.GetAppDeploy().GetClusterRoleEnabled(),
	}, nil
}

func provideDockerComposeRuntimeSettings(c *conf.Server) (appdeploybiz.DockerComposeRuntimeSettings, error) {
	appRunner := c.GetAppRunner()
	enterprise := c.GetEnterprise()
	if err := appdeploy.ValidateAssignmentReconcileInterval(time.Duration(appRunner.GetReconcileIntervalSec()) * time.Second); err != nil {
		return appdeploybiz.DockerComposeRuntimeSettings{}, fmt.Errorf("app-runner reconcile interval: %w", err)
	}
	settings := appdeploybiz.DockerComposeRuntimeSettings{
		Image:                  appRunner.GetImage(),
		InnerSecret:            enterprise.GetApiSecretKey(),
		CodeExecutionEndpoint:  appRunner.GetCodeExecutionEndpoint(),
		CodeExecutionAPIKey:    appRunner.GetCodeExecutionApiKey(),
		WorkerPoolSizeOverride: int(appRunner.GetWorkerPoolSize()),
		ReconcileIntervalSec:   int(appRunner.GetReconcileIntervalSec()),
		PluginDaemonBaseURL:    enterprise.GetPluginManagerHttpAddr(),
		DifyFileAPIBaseURL:     c.GetDify().GetEndpoint(),
		SSRFProxy:              apprunnerconfig.SSRFProxyFromConfig(appRunner.GetSsrfProxy()),
	}
	observability, err := apprunnerconfig.ObservabilityFromConfig(appRunner.GetObservability())
	if err != nil {
		return appdeploybiz.DockerComposeRuntimeSettings{}, fmt.Errorf("app-runner observability config: %w", err)
	}
	if observability != nil {
		settings.Observability = &appdeploybiz.AppRunnerConfigObservability{
			Enabled:                    observability.Enabled,
			OTLPEndpoint:               observability.OTLPEndpoint,
			OTLPProtocol:               observability.OTLPProtocol,
			OTLPAuthHeader:             observability.OTLPAuthHeader,
			TracesSamplerRatio:         observability.TracesSamplerRatio,
			IncludeContent:             observability.IncludeContent,
			RuntimeSignalsEnabled:      observability.RuntimeSignalsEnabled,
			TelemetryLogsStdoutEnabled: observability.TelemetryLogsStdoutEnabled,
		}
	}
	return settings, nil
}

func provideAppDeployEnvironmentProvisioners(kubernetes *appdeployk8s.BackendProvisioner) appdeploybiz.EnvironmentProvisioners {
	return appdeploybiz.EnvironmentProvisioners{kubernetes.Backend(): kubernetes}
}

func provideAppDeployIsolatedRunnerProvisioners(kubernetes *appdeployk8s.BackendProvisioner) appdeploybiz.IsolatedRunnerProvisioners {
	return appdeploybiz.IsolatedRunnerProvisioners{kubernetes.Backend(): kubernetes}
}
