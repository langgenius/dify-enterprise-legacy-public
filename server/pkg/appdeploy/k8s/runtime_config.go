package k8s

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerconfig"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

const appRunnerInnerSecretEnv = "APP_RUNNER_INNER_SECRET"

var (
	ErrInvalidAppRunnerControlEndpoint = errors.New("invalid app-runner control endpoint")
	ErrInvalidCodeExecutionConfig      = errors.New("invalid app-runner code execution config")
	ErrInvalidAppRunnerLaunchSpec      = errors.New("invalid app-runner launch spec")
)

type AppRunnerRuntimeConfig struct {
	InnerSecret            string
	ControlEndpoint        string
	PluginManagerBaseURL   string
	DifyFileAPIBaseURL     string
	PluginDaemonEndpoint   string
	PluginDaemonKey        string
	Image                  string
	ImagePullSecrets       []string
	WorkerPoolSizeOverride int
	ReconcileIntervalSec   int
	CodeExecution          *AppRunnerCodeExecutionConfig
	Observability          *apprunnerconfig.Observability
	MultimodalSendFormat   string
	SSRFProxy              appdeploy.SSRFProxy
}

type AppRunnerCodeExecutionConfig struct {
	Endpoint string
	APIKey   string
}

type AppRunnerLaunchSpec struct {
	Name                   string
	Image                  string
	ConfigYAML             string
	JoinToken              string
	InnerSecret            string
	PluginDaemonEndpoint   string
	PluginDaemonKey        string
	CPU                    appdeploy.MilliCPU
	MaxMemoryMiB           *int64
	WorkerPoolSizeOverride int
	ReconcileIntervalSec   int
	RunnerID               string
	CodeExecution          *AppRunnerCodeExecutionSpec
	Observability          *AppRunnerObservabilitySpec
	MultimodalSendFormat   string
	SSRFProxy              appdeploy.SSRFProxy
}

type AppRunnerCodeExecutionSpec struct {
	Endpoint string
	APIKey   string
}

type AppRunnerObservabilitySpec struct {
	Enabled            bool
	OTLPEndpoint       string
	OTLPProtocol       string
	TracesSamplerRatio float64

	OTLPAuthHeader             string
	IncludeContent             bool
	RuntimeSignalsEnabled      bool
	TelemetryLogsStdoutEnabled bool
}

func NewAppRunnerRuntimeConfig(server *conf.Server) (AppRunnerRuntimeConfig, error) {
	appRunner := server.GetAppRunner()
	enterprise := server.GetEnterprise()
	if err := appdeploy.ValidateAssignmentReconcileInterval(time.Duration(appRunner.GetReconcileIntervalSec()) * time.Second); err != nil {
		return AppRunnerRuntimeConfig{}, fmt.Errorf("app-runner reconcile interval: %w", err)
	}
	observability, err := apprunnerconfig.ObservabilityFromConfig(appRunner.GetObservability())
	if err != nil {
		return AppRunnerRuntimeConfig{}, fmt.Errorf("app-runner observability config: %w", err)
	}
	return AppRunnerRuntimeConfig{
		InnerSecret:            enterprise.GetApiSecretKey(),
		ControlEndpoint:        appRunner.GetControlEndpoint(),
		PluginManagerBaseURL:   enterprise.GetPluginManagerHttpAddr(),
		DifyFileAPIBaseURL:     server.GetDify().GetEndpoint(),
		PluginDaemonEndpoint:   appRunner.GetPluginDaemonEndpoint(),
		PluginDaemonKey:        server.GetDify().GetApiKey(),
		Image:                  appRunner.GetImage(),
		ImagePullSecrets:       splitCommaSeparated(appRunner.GetImagePullSecrets()),
		WorkerPoolSizeOverride: int(appRunner.GetWorkerPoolSize()),
		ReconcileIntervalSec:   int(appRunner.GetReconcileIntervalSec()),
		CodeExecution: &AppRunnerCodeExecutionConfig{
			Endpoint: appRunner.GetCodeExecutionEndpoint(),
			APIKey:   appRunner.GetCodeExecutionApiKey(),
		},
		Observability:        observability,
		MultimodalSendFormat: strings.TrimSpace(appRunner.GetMultimodalSendFormat()),
		SSRFProxy:            apprunnerconfig.SSRFProxyFromConfig(appRunner.GetSsrfProxy()),
	}, nil
}

func (c AppRunnerRuntimeConfig) BuildLaunchSpec(
	env biz.EnvironmentSpec,
	target *biz.IsolatedDeploymentTarget,
	joinToken string,
) (AppRunnerLaunchSpec, error) {
	if err := c.validateLaunchSpec(env, target); err != nil {
		return AppRunnerLaunchSpec{}, err
	}
	runnerID, err := biz.RunnerIDFromJoinToken(joinToken)
	if err != nil {
		return AppRunnerLaunchSpec{}, err
	}
	expectedRunnerID := env.RunnerID
	if target != nil {
		expectedRunnerID = target.RunnerID
	}
	if runnerID != expectedRunnerID {
		return AppRunnerLaunchSpec{}, biz.ErrInvalidRunnerJoinToken
	}
	controlEndpoint, err := ValidateAppRunnerControlEndpoint(c.ControlEndpoint)
	if err != nil {
		return AppRunnerLaunchSpec{}, err
	}
	codeExecution, err := ValidateCodeExecutionConfig(c.CodeExecution)
	if err != nil {
		return AppRunnerLaunchSpec{}, err
	}
	launch := AppRunnerLaunchSpec{
		Name:                   apprunnerroute.BuildAppRunnerServiceName(env.EnvironmentID),
		Image:                  strings.TrimSpace(c.Image),
		JoinToken:              joinToken,
		InnerSecret:            c.InnerSecret,
		PluginDaemonEndpoint:   strings.TrimSpace(c.PluginDaemonEndpoint),
		PluginDaemonKey:        c.PluginDaemonKey,
		CPU:                    env.CPU,
		MaxMemoryMiB:           env.MaxMemoryMiB,
		WorkerPoolSizeOverride: c.WorkerPoolSizeOverride,
		ReconcileIntervalSec:   c.ReconcileIntervalSec,
		RunnerID:               runnerID.String(),
		CodeExecution:          codeExecution,
		Observability:          c.observabilitySpec(),
		MultimodalSendFormat:   c.MultimodalSendFormat,
		SSRFProxy:              c.SSRFProxy,
	}
	if target != nil {
		launch.Name = apprunnerroute.BuildIsolatedAppRunnerName(env.EnvironmentID, target.DeploymentID)
		// env carries the pool and the shared runner's size; an isolated runner
		// gets only what its own deployment was allocated.
		launch.CPU = target.IsolatedCPU
		launch.MaxMemoryMiB = target.MaxMemoryMiB
	}
	launch.ConfigYAML, err = renderAppRunnerConfig(launch, controlEndpoint, c.PluginManagerBaseURL, c.DifyFileAPIBaseURL)
	if err != nil {
		return AppRunnerLaunchSpec{}, err
	}
	return launch, nil
}

func (c AppRunnerRuntimeConfig) validateLaunchSpec(env biz.EnvironmentSpec, target *biz.IsolatedDeploymentTarget) error {
	switch {
	case env.EnvironmentID == uuid.Nil:
		return fmt.Errorf("%w: environment id is required", ErrInvalidAppRunnerLaunchSpec)
	case strings.TrimSpace(env.Name) == "":
		return fmt.Errorf("%w: environment name is required", ErrInvalidAppRunnerLaunchSpec)
	case !env.Mode.Valid():
		return fmt.Errorf("%w: environment mode is invalid", ErrInvalidAppRunnerLaunchSpec)
	case !env.CPU.Valid():
		return fmt.Errorf("%w: environment cpu must be at least %d millicores", ErrInvalidAppRunnerLaunchSpec, appdeploy.MinMilliCPU)
	case strings.TrimSpace(c.Image) == "":
		return fmt.Errorf("%w: app_runner.image is required", ErrInvalidAppRunnerLaunchSpec)
	case strings.TrimSpace(c.PluginManagerBaseURL) == "":
		return fmt.Errorf("%w: plugin_manager_http_addr is required", ErrInvalidAppRunnerLaunchSpec)
	case strings.TrimSpace(c.PluginDaemonEndpoint) == "":
		return fmt.Errorf("%w: app_runner.plugin_daemon_endpoint is required", ErrInvalidAppRunnerLaunchSpec)
	case strings.TrimSpace(c.PluginDaemonKey) == "":
		return fmt.Errorf("%w: dify api_key is required", ErrInvalidAppRunnerLaunchSpec)
	}
	return nil
}

func renderAppRunnerConfig(spec AppRunnerLaunchSpec, controlEndpoint, pluginManagerBaseURL, difyFileAPIBaseURL string) (string, error) {
	options := biz.AppRunnerConfigOptions{
		GRPCEndpoint:           controlEndpoint,
		PluginDaemonBaseURL:    pluginManagerBaseURL,
		DifyFileAPIBaseURL:     difyFileAPIBaseURL,
		RuntimeListenAddr:      fmt.Sprintf(":%d", appRunnerPort),
		CPU:                    spec.CPU,
		WorkerPoolSizeOverride: spec.WorkerPoolSizeOverride,
		ReconcileIntervalSec:   spec.ReconcileIntervalSec,
		SSRFProxy:              spec.SSRFProxy,
	}
	if spec.InnerSecret != "" {
		options.InnerSecretEnvPlaceholder = "${" + appRunnerInnerSecretEnv + ":}"
	}
	if observability := spec.Observability; observability != nil {
		options.Observability = &biz.AppRunnerConfigObservability{
			Enabled:                    observability.Enabled,
			OTLPEndpoint:               observability.OTLPEndpoint,
			OTLPProtocol:               observability.OTLPProtocol,
			TracesSamplerRatio:         observability.TracesSamplerRatio,
			IncludeContent:             observability.IncludeContent,
			RuntimeSignalsEnabled:      observability.RuntimeSignalsEnabled,
			TelemetryLogsStdoutEnabled: observability.TelemetryLogsStdoutEnabled,
		}
		if observability.OTLPAuthHeader != "" {
			options.Observability.OTLPAuthHeader = "${" + appRunnerOTLPAuthEnvName + ":}"
		}
	}
	yaml, err := biz.RenderAppRunnerConfigYAML(options)
	if err != nil {
		return "", fmt.Errorf("render app-runner config: %w", err)
	}
	return yaml, nil
}

func (c AppRunnerRuntimeConfig) observabilitySpec() *AppRunnerObservabilitySpec {
	if c.Observability == nil || !c.Observability.Enabled {
		return nil
	}
	return &AppRunnerObservabilitySpec{
		Enabled:                    true,
		OTLPEndpoint:               c.Observability.OTLPEndpoint,
		OTLPProtocol:               c.Observability.OTLPProtocol,
		TracesSamplerRatio:         c.Observability.TracesSamplerRatio,
		OTLPAuthHeader:             c.Observability.OTLPAuthHeader,
		IncludeContent:             c.Observability.IncludeContent,
		RuntimeSignalsEnabled:      c.Observability.RuntimeSignalsEnabled,
		TelemetryLogsStdoutEnabled: c.Observability.TelemetryLogsStdoutEnabled,
	}
}

func ValidateAppRunnerControlEndpoint(endpoint string) (string, error) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return "", fmt.Errorf("%w: app_runner.control_endpoint is required", ErrInvalidAppRunnerControlEndpoint)
	}
	parsed, host, err := parseControlEndpoint(endpoint)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidAppRunnerControlEndpoint, err)
	}
	switch parsed.Scheme {
	case "", "http", "grpc", "https", "grpcs":
	default:
		return "", fmt.Errorf("%w: unsupported scheme %q", ErrInvalidAppRunnerControlEndpoint, parsed.Scheme)
	}
	if isUndialableControlHost(host) {
		return "", fmt.Errorf("%w: endpoint host %q is not reachable from app-runner", ErrInvalidAppRunnerControlEndpoint, host)
	}
	return endpoint, nil
}

func ValidateCodeExecutionConfig(config *AppRunnerCodeExecutionConfig) (*AppRunnerCodeExecutionSpec, error) {
	if config == nil {
		return nil, fmt.Errorf("%w: app_runner.code_execution_endpoint is required", ErrInvalidCodeExecutionConfig)
	}
	endpoint := strings.TrimSpace(config.Endpoint)
	if endpoint == "" {
		return nil, fmt.Errorf("%w: app_runner.code_execution_endpoint is required", ErrInvalidCodeExecutionConfig)
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidCodeExecutionConfig, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("%w: unsupported scheme %q", ErrInvalidCodeExecutionConfig, parsed.Scheme)
	}
	if parsed.Host == "" || parsed.Hostname() == "" {
		return nil, fmt.Errorf("%w: missing endpoint host", ErrInvalidCodeExecutionConfig)
	}
	apiKey := strings.TrimSpace(config.APIKey)
	if apiKey == "" {
		return nil, fmt.Errorf("%w: app_runner.code_execution_api_key is required", ErrInvalidCodeExecutionConfig)
	}
	return &AppRunnerCodeExecutionSpec{Endpoint: endpoint, APIKey: apiKey}, nil
}

func splitCommaSeparated(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func parseControlEndpoint(endpoint string) (*url.URL, string, error) {
	if strings.HasPrefix(endpoint, ":") {
		return nil, "", fmt.Errorf("bind address %q is not a dial endpoint", endpoint)
	}
	if strings.Contains(endpoint, "://") {
		parsed, err := url.Parse(endpoint)
		if err != nil {
			return nil, "", err
		}
		if parsed.Host == "" {
			return nil, "", errors.New("missing host")
		}
		return parsed, parsed.Hostname(), nil
	}
	parsed, err := url.Parse("grpcs://" + endpoint)
	if err != nil {
		return nil, "", err
	}
	if parsed.Host == "" || parsed.Hostname() == "" {
		return nil, "", errors.New("missing host")
	}
	return &url.URL{Host: parsed.Host}, parsed.Hostname(), nil
}

func isUndialableControlHost(host string) bool {
	host = strings.TrimSpace(strings.ToLower(host))
	if host == "" || host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsUnspecified() || ip.IsLoopback())
}
