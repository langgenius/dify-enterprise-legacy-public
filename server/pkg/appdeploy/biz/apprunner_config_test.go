package biz_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/app-runner-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
)

func TestRenderAppRunnerConfigYAML_DerivesWorkerPoolSize(t *testing.T) {
	cases := []struct {
		cpu  appdeploy.MilliCPU
		want string
	}{
		{cpu: 2000, want: "worker_pool_size: 16"},
		{cpu: 1000, want: "worker_pool_size: 8"},
		{cpu: 500, want: "worker_pool_size: 4"},
		{cpu: 0, want: "worker_pool_size: 4"},
	}
	for _, tc := range cases {
		out, err := biz.RenderAppRunnerConfigYAML(biz.AppRunnerConfigOptions{
			GRPCEndpoint:         "grpc.example:443",
			PluginDaemonBaseURL:  "http://plugin-daemon:5002",
			CPU:                  tc.cpu,
			ReconcileIntervalSec: 10,
		})
		if err != nil {
			t.Fatalf("RenderAppRunnerConfigYAML(cpu=%v): %v", tc.cpu, err)
		}
		if !strings.Contains(out, tc.want) {
			t.Errorf("cpu=%v: rendered yaml missing %q:\n%s", tc.cpu, tc.want, out)
		}
		if strings.Contains(out, "run_timeout_ms:") || !strings.Contains(out, "cancel_grace_ms: 5000") {
			t.Errorf("rendered yaml must contain cancellation grace without a static run timeout:\n%s", out)
		}
		if !strings.Contains(out, "slim_mode: remote") {
			t.Errorf("rendered yaml must select remote slim mode:\n%s", out)
		}
		if strings.Contains(out, "preload:") || strings.Contains(out, "eager_load_on_bootstrap") ||
			strings.Contains(out, "warm_after_load") || strings.Contains(out, "warm_worker_count") {
			t.Errorf("rendered yaml contains removed warm preload settings:\n%s", out)
		}
		if strings.Contains(out, "max_assigned_deployments:") || strings.Contains(out, "max_assigned_instances:") {
			t.Errorf("rendered yaml must not cap the deployments assigned to a runner:\n%s", out)
		}
		if strings.Contains(out, "unload_require_quiesced") {
			t.Errorf("rendered yaml must not expose the unconditional unload invariant as configuration:\n%s", out)
		}
	}
}

func TestRenderAppRunnerConfigYAML_RendersOnlyReconcileInterval(t *testing.T) {
	out, err := biz.RenderAppRunnerConfigYAML(biz.AppRunnerConfigOptions{
		GRPCEndpoint:         "grpc.example:443",
		PluginDaemonBaseURL:  "http://plugin-daemon:5002",
		ReconcileIntervalSec: 10,
	})
	require.NoError(t, err)
	require.Contains(t, out, "reconcile_interval_sec: 10")
	require.NotContains(t, out, "reset_interval_after_event")
}

func TestRenderAppRunnerConfigYAML_RejectsInvalidReconcileInterval(t *testing.T) {
	for _, seconds := range []int{-1, 0, 61} {
		t.Run(fmt.Sprintf("%d", seconds), func(t *testing.T) {
			_, err := biz.RenderAppRunnerConfigYAML(biz.AppRunnerConfigOptions{
				GRPCEndpoint:         "grpc.example:443",
				PluginDaemonBaseURL:  "http://plugin-daemon:5002",
				ReconcileIntervalSec: seconds,
			})
			require.ErrorContains(t, err, "assignment reconcile interval")
		})
	}
}

func TestRenderAppRunnerConfigYAML_RendersDSLCache(t *testing.T) {
	out, err := biz.RenderAppRunnerConfigYAML(biz.AppRunnerConfigOptions{
		GRPCEndpoint:         "grpc.example:443",
		PluginDaemonBaseURL:  "http://plugin-daemon:5002",
		ReconcileIntervalSec: 10,
	})
	if err != nil {
		t.Fatalf("RenderAppRunnerConfigYAML: %v", err)
	}
	if !strings.Contains(out, "dsl_cache:\n        dir: /tmp/dify-enterprise/apprunner/dsl") {
		t.Fatalf("rendered yaml must contain dsl_cache.dir:\n%s", out)
	}
	if strings.Contains(out, "artifact:") || strings.Contains(out, "yaml_cache_dir:") {
		t.Fatalf("rendered yaml contains removed artifact naming:\n%s", out)
	}
	if strings.Contains(out, "binding_id:") {
		t.Fatalf("rendered yaml contains scope identity already carried by the control token:\n%s", out)
	}
}

func TestRenderAppRunnerConfigYAML_WorkerPoolSizeOverride(t *testing.T) {
	cases := []struct {
		name     string
		cpu      appdeploy.MilliCPU
		override int
		want     string
	}{
		{name: "override wins over derived", cpu: 2000, override: 32, want: "worker_pool_size: 32"},
		{name: "override below derived still wins", cpu: 2000, override: 1, want: "worker_pool_size: 1"},
		{name: "zero override falls back to derived", cpu: 2000, override: 0, want: "worker_pool_size: 16"},
		{name: "negative override falls back to derived", cpu: 2000, override: -5, want: "worker_pool_size: 16"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := biz.RenderAppRunnerConfigYAML(biz.AppRunnerConfigOptions{
				GRPCEndpoint:           "grpc.example:443",
				PluginDaemonBaseURL:    "http://plugin-daemon:5002",
				CPU:                    tc.cpu,
				WorkerPoolSizeOverride: tc.override,
				ReconcileIntervalSec:   10,
			})
			if err != nil {
				t.Fatalf("RenderAppRunnerConfigYAML(cpu=%v, override=%d): %v", tc.cpu, tc.override, err)
			}
			if !strings.Contains(out, tc.want) {
				t.Errorf("cpu=%v override=%d: rendered yaml missing %q:\n%s", tc.cpu, tc.override, tc.want, out)
			}
		})
	}
}

func TestRenderAppRunnerConfigYAML_NoObservabilityWhenUnset(t *testing.T) {
	out, err := biz.RenderAppRunnerConfigYAML(biz.AppRunnerConfigOptions{
		GRPCEndpoint:         "grpc.example:443",
		PluginDaemonBaseURL:  "http://plugin-daemon:5002",
		ReconcileIntervalSec: 10,
	})
	if err != nil {
		t.Fatalf("RenderAppRunnerConfigYAML: %v", err)
	}
	if strings.Contains(out, "observability") {
		t.Fatalf("rendered yaml must not contain observability section when unset:\n%s", out)
	}
	if strings.Contains(out, "readiness:") {
		t.Fatalf("rendered yaml must not contain removed readiness tuning:\n%s", out)
	}
}

func TestRenderAppRunnerConfigYAML_RendersObservability(t *testing.T) {
	out, err := biz.RenderAppRunnerConfigYAML(biz.AppRunnerConfigOptions{
		GRPCEndpoint:         "grpc.example:443",
		PluginDaemonBaseURL:  "http://plugin-daemon:5002",
		ReconcileIntervalSec: 10,
		Observability: &biz.AppRunnerConfigObservability{
			Enabled:                    true,
			OTLPEndpoint:               "enterprise-collector:4317",
			OTLPProtocol:               "grpc",
			OTLPAuthHeader:             "${APP_RUNNER_OTLP_AUTH:}",
			TracesSamplerRatio:         0.25,
			IncludeContent:             true,
			RuntimeSignalsEnabled:      true,
			TelemetryLogsStdoutEnabled: true,
		},
	})
	if err != nil {
		t.Fatalf("RenderAppRunnerConfigYAML: %v", err)
	}
	for _, want := range []string{
		"observability:",
		"enabled: true",
		"otlp_endpoint: enterprise-collector:4317",
		"otlp_protocol: grpc",
		"otlp_auth_header: ${APP_RUNNER_OTLP_AUTH:}",
		"traces_sampler_ratio: 0.25",
		"include_content: true",
		"runtime_signals_enabled: true",
		"telemetry_logs_stdout_enabled: true",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered yaml missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Bearer token") {
		t.Errorf("rendered yaml must not contain raw auth credential:\n%s", out)
	}
	if strings.Contains(out, "deployment_environment") {
		t.Errorf("rendered yaml must not contain deployment_environment:\n%s", out)
	}
}

func TestRenderAppRunnerConfigYAML_IncludeContentOmittedWhenFalse(t *testing.T) {
	out, err := biz.RenderAppRunnerConfigYAML(biz.AppRunnerConfigOptions{
		GRPCEndpoint:         "grpc.example:443",
		PluginDaemonBaseURL:  "http://plugin-daemon:5002",
		ReconcileIntervalSec: 10,
		Observability: &biz.AppRunnerConfigObservability{
			Enabled:      true,
			OTLPEndpoint: "enterprise-collector:4317",
		},
	})
	if err != nil {
		t.Fatalf("RenderAppRunnerConfigYAML: %v", err)
	}
	if strings.Contains(out, "include_content") {
		t.Errorf("rendered yaml must omit include_content when false:\n%s", out)
	}
}

func TestRenderAppRunnerConfigYAML_ObservabilityRoundTrip(t *testing.T) {
	out, err := biz.RenderAppRunnerConfigYAML(biz.AppRunnerConfigOptions{
		GRPCEndpoint:         "grpc.example:443",
		PluginDaemonBaseURL:  "http://plugin-daemon:5002",
		ReconcileIntervalSec: 10,
		Observability: &biz.AppRunnerConfigObservability{
			Enabled:                    true,
			OTLPEndpoint:               "enterprise-collector:4317",
			OTLPProtocol:               "http/protobuf",
			OTLPAuthHeader:             "${APP_RUNNER_OTLP_AUTH:}",
			TracesSamplerRatio:         0.5,
			IncludeContent:             true,
			RuntimeSignalsEnabled:      true,
			TelemetryLogsStdoutEnabled: true,
		},
	})
	if err != nil {
		t.Fatalf("RenderAppRunnerConfigYAML: %v", err)
	}

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(out), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	t.Setenv("APP_RUNNER_OTLP_AUTH", "Bearer token")
	bc, cleanup, err := bootstrap.LoadConfig[conf.Bootstrap](path, bootstrap.WithEnvSource())
	if err != nil {
		t.Fatalf("LoadConfig[conf.Bootstrap]: %v\nyaml:\n%s", err, out)
	}
	defer cleanup()

	obs := bc.GetServer().GetObservability()
	if obs == nil {
		t.Fatalf("parsed config has nil Server.Observability\nyaml:\n%s", out)
	}
	if !obs.GetEnabled() {
		t.Errorf("Observability.Enabled = false, want true")
	}
	if got := obs.GetOtlpEndpoint(); got != "enterprise-collector:4317" {
		t.Errorf("Observability.OtlpEndpoint = %q, want %q", got, "enterprise-collector:4317")
	}
	if got := obs.GetOtlpProtocol(); got != "http/protobuf" {
		t.Errorf("Observability.OtlpProtocol = %q, want %q", got, "http/protobuf")
	}
	if got := obs.GetOtlpAuthHeader(); got != "Bearer token" {
		t.Errorf("Observability.OtlpAuthHeader = %q, want %q", got, "Bearer token")
	}
	if got := obs.GetTracesSamplerRatio(); got != 0.5 {
		t.Errorf("Observability.TracesSamplerRatio = %v, want 0.5", got)
	}
	if !obs.GetIncludeContent() {
		t.Errorf("Observability.IncludeContent = false, want true (proves the rendered include_content key deserializes through proto field 8)")
	}
	if !obs.GetRuntimeSignalsEnabled() {
		t.Error("Observability.RuntimeSignalsEnabled = false, want true")
	}
	if !obs.GetTelemetryLogsStdoutEnabled() {
		t.Error("Observability.TelemetryLogsStdoutEnabled = false, want true")
	}
}

func TestRenderAppRunnerConfigYAML_RendersSSRFProxyOnlyWhenSet(t *testing.T) {
	out, err := biz.RenderAppRunnerConfigYAML(biz.AppRunnerConfigOptions{
		GRPCEndpoint:         "grpc.example:443",
		PluginDaemonBaseURL:  "http://plugin-daemon:5002",
		ReconcileIntervalSec: 10,
	})
	if err != nil {
		t.Fatalf("RenderAppRunnerConfigYAML: %v", err)
	}
	if strings.Contains(out, "ssrf_proxy") {
		t.Fatalf("rendered yaml must omit ssrf_proxy when unset:\n%s", out)
	}

	out, err = biz.RenderAppRunnerConfigYAML(biz.AppRunnerConfigOptions{
		GRPCEndpoint:         "grpc.example:443",
		PluginDaemonBaseURL:  "http://plugin-daemon:5002",
		ReconcileIntervalSec: 10,
		SSRFProxy: appdeploy.SSRFProxy{
			HTTPURL:  "http://ssrf-proxy:3128",
			HTTPSURL: "http://ssrf-proxy:3129",
		},
	})
	if err != nil {
		t.Fatalf("RenderAppRunnerConfigYAML: %v", err)
	}
	want := "ssrf_proxy:\n        http_url: http://ssrf-proxy:3128\n        https_url: http://ssrf-proxy:3129"
	if !strings.Contains(out, want) {
		t.Fatalf("rendered yaml must carry the proxy urls:\n%s", out)
	}
}
