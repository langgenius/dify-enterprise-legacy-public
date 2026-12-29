package k8s

import (
	"errors"
	"fmt"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestNewAppRunnerRuntimeConfig_ReadsSSRFProxyFromConfig(t *testing.T) {
	server := testRuntimeConfigServer()
	server.AppRunner.SsrfProxy = &conf.Server_AppRunner_SsrfProxy{
		HttpUrl:  "http://ssrf-proxy:3128",
		HttpsUrl: "http://ssrf-proxy:3129",
	}

	runtimeConfig, err := NewAppRunnerRuntimeConfig(server)
	require.NoError(t, err)
	proxy := runtimeConfig.SSRFProxy

	require.Equal(t, appdeploy.SSRFProxy{
		HTTPURL:  "http://ssrf-proxy:3128",
		HTTPSURL: "http://ssrf-proxy:3129",
	}, proxy)
	require.True(t, proxy.Configured())
}

func TestNewAppRunnerRuntimeConfig_ReadsMultimodalSendFormatFromConfig(t *testing.T) {
	t.Run("absent when app-runner has none", func(t *testing.T) {
		runtimeConfig, err := NewAppRunnerRuntimeConfig(testRuntimeConfigServer())
		require.NoError(t, err)
		require.Empty(t, runtimeConfig.MultimodalSendFormat)
	})

	t.Run("carried verbatim so the worker reads what Dify reads", func(t *testing.T) {
		server := testRuntimeConfigServer()
		server.AppRunner.MultimodalSendFormat = "url"

		runtimeConfig, err := NewAppRunnerRuntimeConfig(server)
		require.NoError(t, err)
		require.Equal(t, "url", runtimeConfig.MultimodalSendFormat)
	})
}

func TestNewAppRunnerRuntimeConfig_RejectsInvalidObservabilityConfig(t *testing.T) {
	server := testRuntimeConfigServer()
	server.AppRunner.Observability = &conf.Server_AppRunner_Observability{
		OtlpEndpoint:       "enterprise-collector:4317",
		TracesSamplerRatio: 1.1,
	}

	_, err := NewAppRunnerRuntimeConfig(server)
	require.ErrorContains(t, err, "traces sampler ratio")
}

func TestNewAppRunnerRuntimeConfig_RejectsInvalidReconcileInterval(t *testing.T) {
	for _, seconds := range []int32{-1, 0, 61} {
		t.Run(fmt.Sprintf("%d", seconds), func(t *testing.T) {
			server := testRuntimeConfigServer()
			server.AppRunner.ReconcileIntervalSec = seconds

			_, err := NewAppRunnerRuntimeConfig(server)
			require.ErrorContains(t, err, "app-runner reconcile interval")
		})
	}
}

func TestAppRunnerEndpointValidationPreservesParseCause(t *testing.T) {
	t.Run("control endpoint", func(t *testing.T) {
		_, err := ValidateAppRunnerControlEndpoint("https://example.com/%")
		require.ErrorIs(t, err, ErrInvalidAppRunnerControlEndpoint)

		var escapeErr url.EscapeError
		require.True(t, errors.As(err, &escapeErr))
	})

	t.Run("code execution endpoint", func(t *testing.T) {
		_, err := ValidateCodeExecutionConfig(&AppRunnerCodeExecutionConfig{
			Endpoint: "https://example.com/%",
			APIKey:   "secret",
		})
		require.ErrorIs(t, err, ErrInvalidCodeExecutionConfig)

		var escapeErr url.EscapeError
		require.True(t, errors.As(err, &escapeErr))
	})
}

func TestValidateAppRunnerControlEndpoint_SupportedSchemes(t *testing.T) {
	tests := []struct {
		name     string
		endpoint string
		wantErr  bool
	}{
		{name: "https", endpoint: "https://control.internal:5000"},
		{name: "grpcs", endpoint: "grpcs://control.internal:5000"},
		{name: "http", endpoint: "http://control.internal:5000"},
		{name: "grpc", endpoint: "grpc://control.internal:5000"},
		{name: "bare address", endpoint: "control.internal:5000"},
		{name: "unsupported scheme", endpoint: "ftp://control.internal:5000", wantErr: true},
		{name: "empty", wantErr: true},
		{name: "wildcard host", endpoint: "grpc://0.0.0.0:9000", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ValidateAppRunnerControlEndpoint(tt.endpoint)
			if tt.wantErr {
				require.ErrorIs(t, err, ErrInvalidAppRunnerControlEndpoint)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.endpoint, got)
		})
	}
}

func TestAppRunnerRuntimeConfigBuildLaunchSpec_RejectsInvalidIdentities(t *testing.T) {
	validEnvironment := biz.EnvironmentSpec{
		EnvironmentID: uuid.New(),
		RunnerID:      uuid.New(),
		Name:          "prod",
		Mode:          appdeploy.EnvironmentModeIsolated,
		Backend:       appdeploy.EnvironmentBackendKubernetes,
		CPU:           2 * appdeploy.MilliCPUPerCore,
	}
	validTarget := biz.IsolatedDeploymentTarget{
		RunnerID:     uuid.New(),
		TenantID:     uuid.New(),
		DeploymentID: uuid.New(),
		AppID:        uuid.New(),
	}
	tests := []struct {
		name   string
		shared bool
		mutate func(*biz.EnvironmentSpec, *biz.IsolatedDeploymentTarget)
	}{
		{name: "missing environment id", mutate: func(env *biz.EnvironmentSpec, _ *biz.IsolatedDeploymentTarget) { env.EnvironmentID = uuid.Nil }},
		{name: "non-positive shared cpu", shared: true, mutate: func(env *biz.EnvironmentSpec, _ *biz.IsolatedDeploymentTarget) { env.CPU = 0 }},
	}

	config := AppRunnerRuntimeConfig{
		ControlEndpoint:      "grpc://control.internal:5000",
		PluginManagerBaseURL: "http://plugin-manager.internal:8084",
		PluginDaemonEndpoint: "http://dify-plugin-daemon-svc.dify.svc:5002",
		PluginDaemonKey:      "plugin-daemon-key",
		Image:                "app-runner:test",
		ReconcileIntervalSec: testReconcileIntervalSec,
		CodeExecution: &AppRunnerCodeExecutionConfig{
			Endpoint: "http://sandbox.internal:8194",
			APIKey:   "sandbox-key",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := validEnvironment
			target := validTarget
			tt.mutate(&env, &target)
			targetArg := &target
			if tt.shared {
				env.Mode = appdeploy.EnvironmentModeShared
				targetArg = nil
			}

			_, err := config.BuildLaunchSpec(env, targetArg, "invalid")
			require.ErrorIs(t, err, ErrInvalidAppRunnerLaunchSpec)
		})
	}
}

func TestAppRunnerRuntimeConfigBuildLaunchSpec_UsesIssuedJoinToken(t *testing.T) {
	environmentID := uuid.New()
	tenantID := uuid.New()
	deploymentID := uuid.New()
	config := AppRunnerRuntimeConfig{
		ControlEndpoint:      "grpc://control.internal:5000",
		PluginManagerBaseURL: "http://plugin-manager.internal:8084",
		PluginDaemonEndpoint: "http://dify-plugin-daemon-svc.dify.svc:5002",
		PluginDaemonKey:      "plugin-daemon-key",
		Image:                "app-runner:test",
		ReconcileIntervalSec: testReconcileIntervalSec,
		CodeExecution: &AppRunnerCodeExecutionConfig{
			Endpoint: "http://sandbox.internal:8194",
			APIKey:   "sandbox-key",
		},
	}
	environment := biz.EnvironmentSpec{
		EnvironmentID: environmentID,
		RunnerID:      uuid.New(),
		Name:          "prod",
		Mode:          appdeploy.EnvironmentModeShared,
		Backend:       appdeploy.EnvironmentBackendKubernetes,
		CPU:           2 * appdeploy.MilliCPUPerCore,
	}
	target := biz.IsolatedDeploymentTarget{
		RunnerID:     uuid.New(),
		TenantID:     tenantID,
		DeploymentID: deploymentID,
		AppID:        uuid.New(),
		IsolatedCPU:  750,
	}
	tests := []struct {
		name    string
		mode    appdeploy.EnvironmentMode
		target  *biz.IsolatedDeploymentTarget
		wantCPU appdeploy.MilliCPU
	}{
		// A shared environment has one runner, so it gets the whole pool. An
		// isolated runner gets only the share its deployment was allocated out of
		// that pool, which is why the two rows disagree while the pool is the same.
		{name: "shared runner", mode: appdeploy.EnvironmentModeShared, wantCPU: 2 * appdeploy.MilliCPUPerCore},
		{
			name:    "isolated runner",
			mode:    appdeploy.EnvironmentModeIsolated,
			target:  &target,
			wantCPU: 750,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := environment
			env.Mode = tt.mode
			runnerID := env.RunnerID
			if tt.target != nil {
				runnerID = tt.target.RunnerID
			}
			issued, err := biz.NewRunnerJoinToken(runnerID)
			joinToken := issued.Token
			require.NoError(t, err)
			launch, err := config.BuildLaunchSpec(env, tt.target, joinToken)
			require.NoError(t, err)

			require.Equal(t, joinToken, launch.JoinToken)
			require.Equal(t, config.PluginDaemonEndpoint, launch.PluginDaemonEndpoint)
			require.Equal(t, config.PluginDaemonKey, launch.PluginDaemonKey)
			require.Equal(t, runnerID.String(), launch.RunnerID)
			require.Equal(t, tt.wantCPU, launch.CPU)
			require.Contains(t, launch.ConfigYAML, "reconcile_interval_sec: 10")
		})
	}
}

func TestAppRunnerRuntimeConfigBuildLaunchSpec_CarriesSSRFProxyIntoTheRenderedConfig(t *testing.T) {
	config := AppRunnerRuntimeConfig{
		ControlEndpoint:      "grpc://control.internal:5000",
		PluginManagerBaseURL: "http://plugin-manager.internal:8084",
		PluginDaemonEndpoint: "http://dify-plugin-daemon-svc.dify.svc:5002",
		PluginDaemonKey:      "plugin-daemon-key",
		Image:                "app-runner:test",
		ReconcileIntervalSec: testReconcileIntervalSec,
		CodeExecution: &AppRunnerCodeExecutionConfig{
			Endpoint: "http://sandbox.internal:8194",
			APIKey:   "sandbox-key",
		},
		SSRFProxy: appdeploy.SSRFProxy{AllURL: "http://ssrf-proxy:3128"},
	}
	environment := biz.EnvironmentSpec{
		EnvironmentID: uuid.New(),
		RunnerID:      uuid.New(),
		Name:          "prod",
		Mode:          appdeploy.EnvironmentModeShared,
		Backend:       appdeploy.EnvironmentBackendKubernetes,
		CPU:           2 * appdeploy.MilliCPUPerCore,
	}
	issued, err := biz.NewRunnerJoinToken(environment.RunnerID)
	joinToken := issued.Token
	require.NoError(t, err)

	launch, err := config.BuildLaunchSpec(environment, nil, joinToken)
	require.NoError(t, err)

	require.Equal(t, config.SSRFProxy, launch.SSRFProxy)
	require.Contains(t, launch.ConfigYAML, "all_url: http://ssrf-proxy:3128")
}

func testRuntimeConfigServer() *conf.Server {
	return &conf.Server{AppRunner: &conf.Server_AppRunner{
		ReconcileIntervalSec: testReconcileIntervalSec,
	}}
}
