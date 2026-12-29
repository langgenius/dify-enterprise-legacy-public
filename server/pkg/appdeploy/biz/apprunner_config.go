package biz

import (
	"fmt"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type AppRunnerConfigOptions struct {
	GRPCEndpoint        string
	PluginDaemonBaseURL string
	DifyFileAPIBaseURL  string
	RuntimeListenAddr   string

	CPU appdeploy.MilliCPU

	WorkerPoolSizeOverride int
	ReconcileIntervalSec   int
	SlimMode               string

	// InnerSecretEnvPlaceholder, when set, renders the control_plane.inner_secret
	// field as an env placeholder (e.g. "${APP_RUNNER_INNER_SECRET:}"); the raw
	// secret travels via Secret-backed env, never the ConfigMap.
	InnerSecretEnvPlaceholder string

	Observability *AppRunnerConfigObservability

	SSRFProxy appdeploy.SSRFProxy
}

type AppRunnerConfigObservability struct {
	Enabled                    bool
	OTLPEndpoint               string
	OTLPProtocol               string
	OTLPHeaders                map[string]string
	OTLPAuthHeader             string
	TracesSamplerRatio         float64
	IncludeContent             bool
	RuntimeSignalsEnabled      bool
	TelemetryLogsStdoutEnabled bool
}

type appRunnerConfigDocument struct {
	Server appRunnerServerConfig `yaml:"server"`
}

type appRunnerServerConfig struct {
	RuntimeListenAddr string                        `yaml:"runtime_listen_addr"`
	ControlPlane      appRunnerControlPlaneConfig   `yaml:"control_plane"`
	DSLCache          appRunnerDSLCacheConfig       `yaml:"dsl_cache"`
	PluginDaemon      appRunnerPluginDaemonConfig   `yaml:"plugin_daemon"`
	DifyFileAPI       appRunnerDifyFileAPIConfig    `yaml:"dify_file_api"`
	Runtime           appRunnerRuntimeConfig        `yaml:"runtime"`
	Advanced          appRunnerAdvancedConfig       `yaml:"advanced"`
	Observability     *appRunnerObservabilityConfig `yaml:"observability,omitempty"`
	SSRFProxy         *appRunnerSSRFProxyConfig     `yaml:"ssrf_proxy,omitempty"`
}

type appRunnerControlPlaneConfig struct {
	GRPCEndpoint string `yaml:"grpc_endpoint"`
	InnerSecret  string `yaml:"inner_secret,omitempty"`
}

type appRunnerDSLCacheConfig struct {
	Dir string `yaml:"dir"`
}

type appRunnerPluginDaemonConfig struct {
	BaseURL string `yaml:"base_url"`
}

type appRunnerDifyFileAPIConfig struct {
	BaseURL string `yaml:"base_url"`
}

type appRunnerSSRFProxyConfig struct {
	AllURL   string `yaml:"all_url,omitempty"`
	HTTPURL  string `yaml:"http_url,omitempty"`
	HTTPSURL string `yaml:"https_url,omitempty"`
}

type appRunnerRuntimeConfig struct {
	MaxParallelLoads     int `yaml:"max_parallel_loads"`
	InflightRequestLimit int `yaml:"inflight_request_limit"`
}

type appRunnerAdvancedConfig struct {
	Polling appRunnerPollingConfig `yaml:"polling"`
	Graphon appRunnerGraphonConfig `yaml:"graphon"`
}

type appRunnerPollingConfig struct {
	ReconcileIntervalSec int `yaml:"reconcile_interval_sec"`
}

type appRunnerGraphonConfig struct {
	PythonBin        string `yaml:"python_bin"`
	ScriptPath       string `yaml:"script_path"`
	StartupTimeoutMS int    `yaml:"startup_timeout_ms"`
	CancelGraceMS    int    `yaml:"cancel_grace_ms"`
	WorkerPoolSize   int    `yaml:"worker_pool_size"`
	SlimMode         string `yaml:"slim_mode"`
	SlimBinary       string `yaml:"slim_binary,omitempty"`
	SlimPluginDir    string `yaml:"slim_plugin_dir,omitempty"`
}

type appRunnerObservabilityConfig struct {
	Enabled                    bool              `yaml:"enabled"`
	OTLPEndpoint               string            `yaml:"otlp_endpoint,omitempty"`
	OTLPProtocol               string            `yaml:"otlp_protocol,omitempty"`
	OTLPHeaders                map[string]string `yaml:"otlp_headers,omitempty"`
	OTLPAuthHeader             string            `yaml:"otlp_auth_header,omitempty"`
	TracesSamplerRatio         float64           `yaml:"traces_sampler_ratio,omitempty"`
	IncludeContent             bool              `yaml:"include_content,omitempty"`
	RuntimeSignalsEnabled      bool              `yaml:"runtime_signals_enabled,omitempty"`
	TelemetryLogsStdoutEnabled bool              `yaml:"telemetry_logs_stdout_enabled"`
}

func RenderAppRunnerConfigYAML(opts AppRunnerConfigOptions) (string, error) {
	if err := appdeploy.ValidateAssignmentReconcileInterval(time.Duration(opts.ReconcileIntervalSec) * time.Second); err != nil {
		return "", fmt.Errorf("app-runner reconcile interval: %w", err)
	}
	runtimeListenAddr := opts.RuntimeListenAddr
	if runtimeListenAddr == "" {
		runtimeListenAddr = ":5001"
	}
	workerPoolSize := ResolveWorkerPoolSize(opts.CPU, opts.WorkerPoolSizeOverride)
	slimMode := appRunnerSlimMode(opts.SlimMode)
	doc := appRunnerConfigDocument{
		Server: appRunnerServerConfig{
			RuntimeListenAddr: runtimeListenAddr,
			ControlPlane: appRunnerControlPlaneConfig{
				GRPCEndpoint: opts.GRPCEndpoint,
				InnerSecret:  opts.InnerSecretEnvPlaceholder,
			},
			DSLCache: appRunnerDSLCacheConfig{
				Dir: "/tmp/dify-enterprise/apprunner/dsl",
			},
			PluginDaemon: appRunnerPluginDaemonConfig{
				BaseURL: opts.PluginDaemonBaseURL,
			},
			DifyFileAPI: appRunnerDifyFileAPIConfig{
				BaseURL: opts.DifyFileAPIBaseURL,
			},
			Runtime: appRunnerRuntimeConfig{
				MaxParallelLoads:     4,
				InflightRequestLimit: 200,
			},
			Advanced: appRunnerAdvancedConfig{
				Polling: appRunnerPollingConfig{
					ReconcileIntervalSec: opts.ReconcileIntervalSec,
				},
				Graphon: appRunnerGraphonConfig{
					PythonBin:        "/app/hack/runtime/app-runner/graphon/.venv/bin/python",
					ScriptPath:       "/app/hack/runtime/app-runner/graphon_runner_server.py",
					StartupTimeoutMS: 10000,
					CancelGraceMS:    int(appdeploy.RuntimeCancelGrace.Milliseconds()),
					WorkerPoolSize:   workerPoolSize,
					SlimMode:         slimMode,
				},
			},
		},
	}
	if slimMode == "local" {
		doc.Server.Advanced.Graphon.SlimBinary = "/app/hack/runtime/app-runner/slim"
		doc.Server.Advanced.Graphon.SlimPluginDir = "/app/hack/runtime/app-runner/.slim/plugins"
	}
	if proxy := opts.SSRFProxy; proxy != (appdeploy.SSRFProxy{}) {
		doc.Server.SSRFProxy = &appRunnerSSRFProxyConfig{
			AllURL:   proxy.AllURL,
			HTTPURL:  proxy.HTTPURL,
			HTTPSURL: proxy.HTTPSURL,
		}
	}
	if obs := opts.Observability; obs != nil {
		doc.Server.Observability = &appRunnerObservabilityConfig{
			Enabled:                    obs.Enabled,
			OTLPEndpoint:               obs.OTLPEndpoint,
			OTLPProtocol:               obs.OTLPProtocol,
			OTLPHeaders:                obs.OTLPHeaders,
			OTLPAuthHeader:             obs.OTLPAuthHeader,
			TracesSamplerRatio:         obs.TracesSamplerRatio,
			IncludeContent:             obs.IncludeContent,
			RuntimeSignalsEnabled:      obs.RuntimeSignalsEnabled,
			TelemetryLogsStdoutEnabled: obs.TelemetryLogsStdoutEnabled,
		}
	}
	out, err := yaml.Marshal(doc)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func appRunnerSlimMode(mode string) string {
	if strings.TrimSpace(mode) == "" {
		return "remote"
	}
	return strings.TrimSpace(mode)
}
