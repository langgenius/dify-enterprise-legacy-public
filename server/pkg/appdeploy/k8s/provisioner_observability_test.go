package k8s

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerconfig"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func testEnvironmentSpec() biz.EnvironmentSpec {
	return biz.EnvironmentSpec{
		EnvironmentID: uuid.New(),
		RunnerID:      uuid.New(),
		Name:          "prod",
		Mode:          appdeploy.EnvironmentModeShared,
		Namespace:     "ns",
		CPU:           6 * appdeploy.MilliCPUPerCore,
	}
}

func TestBuildAppRunnerApplySpec_NoObservabilityWhenUnconfigured(t *testing.T) {
	client := &fakeProbeClient{}
	exec := newBackendProvisionerForTest(
		func(biz.EnvironmentSpec) (ProbeClient, error) { return client, nil },
		AppRunnerRuntimeConfig{
			ControlEndpoint:      "grpc.example:443",
			Image:                "img",
			PluginManagerBaseURL: "http://plugin-manager:8084",
			PluginDaemonEndpoint: "http://dify-plugin-daemon-svc.dify.svc:5002",
			PluginDaemonKey:      "plugin-daemon-key",
			CodeExecution:        testCodeExecutionConfig(),
		},
		nil,
		newFakeRunnerJoinTokens(),
	)
	spec, err := exec.buildAppRunnerApplySpec(
		context.Background(),
		client,
		testEnvironmentSpec(),
	)
	if err != nil {
		t.Fatalf("buildAppRunnerApplySpec: %v", err)
	}
	if spec.Observability != nil {
		t.Fatalf("Observability = %+v, want nil when unconfigured", spec.Observability)
	}
}

func TestBuildAppRunnerApplySpec_DisabledObservabilityYieldsNilSpec(t *testing.T) {
	client := &fakeProbeClient{}
	exec := newBackendProvisionerForTest(
		func(biz.EnvironmentSpec) (ProbeClient, error) { return client, nil },
		AppRunnerRuntimeConfig{
			ControlEndpoint:      "grpc.example:443",
			PluginManagerBaseURL: "http://plugin-manager:8084",
			PluginDaemonEndpoint: "http://dify-plugin-daemon-svc.dify.svc:5002",
			PluginDaemonKey:      "plugin-daemon-key",
			Image:                "img",
			CodeExecution:        testCodeExecutionConfig(),
			Observability: &apprunnerconfig.Observability{
				Enabled:      false,
				OTLPEndpoint: "enterprise-collector:4317",
			},
		},
		nil,
		newFakeRunnerJoinTokens(),
	)
	spec, err := exec.buildAppRunnerApplySpec(
		context.Background(),
		client,
		testEnvironmentSpec(),
	)
	if err != nil {
		t.Fatalf("buildAppRunnerApplySpec: %v", err)
	}
	if spec.Observability != nil {
		t.Fatalf("Observability = %+v, want nil when disabled", spec.Observability)
	}
}

func TestBuildAppRunnerApplySpec_EnabledObservabilityPopulatesSpec(t *testing.T) {
	client := &fakeProbeClient{}
	exec := newBackendProvisionerForTest(
		func(biz.EnvironmentSpec) (ProbeClient, error) { return client, nil },
		AppRunnerRuntimeConfig{
			ControlEndpoint:      "grpc.example:443",
			PluginManagerBaseURL: "http://plugin-manager:8084",
			PluginDaemonEndpoint: "http://dify-plugin-daemon-svc.dify.svc:5002",
			PluginDaemonKey:      "plugin-daemon-key",
			Image:                "img",
			CodeExecution:        testCodeExecutionConfig(),
			Observability: &apprunnerconfig.Observability{
				Enabled:                    true,
				OTLPEndpoint:               "enterprise-collector:4317",
				OTLPProtocol:               "grpc",
				TracesSamplerRatio:         0.3,
				OTLPAuthHeader:             "Bearer token",
				IncludeContent:             true,
				RuntimeSignalsEnabled:      true,
				TelemetryLogsStdoutEnabled: true,
			},
		},
		nil,
		newFakeRunnerJoinTokens(),
	)
	spec, err := exec.buildAppRunnerApplySpec(
		context.Background(),
		client,
		testEnvironmentSpec(),
	)
	if err != nil {
		t.Fatalf("buildAppRunnerApplySpec: %v", err)
	}
	obs := spec.Observability
	if obs == nil {
		t.Fatal("Observability = nil, want populated spec")
	}
	if !obs.Enabled {
		t.Errorf("Observability.Enabled = false, want true")
	}
	if obs.OTLPEndpoint != "enterprise-collector:4317" {
		t.Errorf("OTLPEndpoint = %q, want %q", obs.OTLPEndpoint, "enterprise-collector:4317")
	}
	if obs.OTLPProtocol != "grpc" {
		t.Errorf("OTLPProtocol = %q, want %q", obs.OTLPProtocol, "grpc")
	}
	if obs.TracesSamplerRatio != 0.3 {
		t.Errorf("TracesSamplerRatio = %v, want 0.3", obs.TracesSamplerRatio)
	}
	if obs.OTLPAuthHeader != "Bearer token" {
		t.Errorf("OTLPAuthHeader = %q, want Bearer token", obs.OTLPAuthHeader)
	}
	if !obs.IncludeContent {
		t.Errorf("Observability.IncludeContent = false, want true")
	}
	if !obs.RuntimeSignalsEnabled {
		t.Error("Observability.RuntimeSignalsEnabled = false, want true")
	}
	if !obs.TelemetryLogsStdoutEnabled {
		t.Error("Observability.TelemetryLogsStdoutEnabled = false, want true")
	}

	res := mustNewAppRunnerK8sResources(t, spec)
	cm := res.ConfigMap.Data[appRunnerConfigKey]
	if !strings.Contains(cm, "observability:") || !strings.Contains(cm, "enabled: true") {
		t.Errorf("ConfigMap missing observability section:\n%s", cm)
	}
	if !strings.Contains(cm, "otlp_endpoint: enterprise-collector:4317") {
		t.Errorf("ConfigMap missing otlp_endpoint:\n%s", cm)
	}
	if !strings.Contains(cm, "otlp_auth_header: ${APP_RUNNER_OTLP_AUTH:}") {
		t.Errorf("ConfigMap missing otlp auth env placeholder:\n%s", cm)
	}
	if !strings.Contains(cm, "include_content: true") {
		t.Errorf("ConfigMap missing include_content:\n%s", cm)
	}
	if !strings.Contains(cm, "runtime_signals_enabled: true") {
		t.Errorf("ConfigMap missing runtime_signals_enabled:\n%s", cm)
	}
	if !strings.Contains(cm, "telemetry_logs_stdout_enabled: true") {
		t.Errorf("ConfigMap missing telemetry_logs_stdout_enabled:\n%s", cm)
	}
	if strings.Contains(cm, "Bearer token") {
		t.Errorf("ConfigMap must not carry raw auth credential:\n%s", cm)
	}
	if findEnv(res.Deployment.Spec.Template.Spec.Containers[0].Env, "APP_RUNNER_OTLP_AUTH") == nil {
		t.Errorf("Deployment missing APP_RUNNER_OTLP_AUTH env")
	}
}
