package apprunner

import (
	"testing"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/app-runner-conf/v1"
	"github.com/stretchr/testify/require"
)

func TestValidateConfig(t *testing.T) {
	cfg := validTestConfig()

	require.NoError(t, ValidateConfig(cfg))
}

func TestValidateConfigRequiresControlPlaneGRPCEndpoint(t *testing.T) {
	cfg := validTestConfig()
	cfg.Server.ControlPlane.GrpcEndpoint = ""

	err := ValidateConfig(cfg)
	require.ErrorContains(t, err, "server.control_plane.grpc_endpoint is required")
}

func TestValidateConfigRequiresGraphonCancelGrace(t *testing.T) {
	cfg := validTestConfig()
	cfg.Server.Advanced.Graphon.CancelGraceMs = 0

	err := ValidateConfig(cfg)
	require.ErrorContains(t, err, "server.advanced.graphon.cancel_grace_ms must be > 0")
}

func TestValidateConfigRequiresRuntimeTimingContract(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*conf.Server_Advanced_Graphon)
		field  string
	}{
		{
			name: "cancel grace",
			mutate: func(graphon *conf.Server_Advanced_Graphon) {
				graphon.CancelGraceMs--
			},
			field: "cancel_grace_ms",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validTestConfig()
			tt.mutate(cfg.Server.Advanced.Graphon)

			err := ValidateConfig(cfg)
			require.ErrorContains(t, err, tt.field+" must match the AppDeploy runtime timing contract")
		})
	}
}

func TestValidateConfigSlimMode(t *testing.T) {
	t.Run("local does not require plugin daemon", func(t *testing.T) {
		cfg := validTestConfig()
		cfg.Server.Advanced.Graphon.SlimMode = slimModeLocal
		cfg.Server.Advanced.Graphon.SlimBinary = "/usr/local/bin/slim"
		cfg.Server.Advanced.Graphon.SlimPluginDir = "/tmp/slim-plugins"
		cfg.Server.PluginDaemon = nil

		require.NoError(t, ValidateConfig(cfg))
	})

	t.Run("remote requires plugin daemon", func(t *testing.T) {
		cfg := validTestConfig()
		cfg.Server.PluginDaemon = nil

		err := ValidateConfig(cfg)
		require.ErrorContains(t, err, "server.plugin_daemon.base_url is required")
	})

	t.Run("mode is required", func(t *testing.T) {
		cfg := validTestConfig()
		cfg.Server.Advanced.Graphon.SlimMode = ""

		err := ValidateConfig(cfg)
		require.ErrorContains(t, err, "server.advanced.graphon.slim_mode must be one of")
	})
}

func TestValidateConfigRunSecretsRefreshInterval(t *testing.T) {
	tests := []struct {
		name    string
		seconds int32
		wantErr bool
	}{
		{name: "default", seconds: 0},
		{name: "minimum", seconds: 15},
		{name: "maximum", seconds: 300},
		{name: "negative", seconds: -1, wantErr: true},
		{name: "below minimum", seconds: 14, wantErr: true},
		{name: "above maximum", seconds: 301, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validTestConfig()
			cfg.Server.Runtime.RunSecretsRefreshIntervalSec = tt.seconds

			err := ValidateConfig(cfg)
			if tt.wantErr {
				require.ErrorContains(t, err, "server.runtime.run_secrets_refresh_interval_sec must be 0 or between 15 and 300")
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestValidateConfigReconcileInterval(t *testing.T) {
	tests := []struct {
		name    string
		seconds int32
		wantErr bool
	}{
		{name: "minimum", seconds: 1},
		{name: "configured", seconds: 10},
		{name: "maximum", seconds: 60},
		{name: "zero", seconds: 0, wantErr: true},
		{name: "negative", seconds: -1, wantErr: true},
		{name: "above maximum", seconds: 61, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validTestConfig()
			cfg.Server.Advanced.Polling.ReconcileIntervalSec = tt.seconds

			err := ValidateConfig(cfg)
			if tt.wantErr {
				require.ErrorContains(t, err, "server.advanced.polling.reconcile_interval_sec")
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestValidateObservability(t *testing.T) {
	tests := []struct {
		name    string
		obs     *conf.Server_Observability
		wantErr string
	}{
		{
			name:    "nil segment is allowed",
			obs:     nil,
			wantErr: "",
		},
		{
			name:    "disabled segment is allowed even when empty",
			obs:     &conf.Server_Observability{Enabled: false},
			wantErr: "",
		},
		{
			name: "disabled segment ignores otherwise-invalid fields",
			obs: &conf.Server_Observability{
				Enabled:            false,
				OtlpProtocol:       "kafka",
				TracesSamplerRatio: 9,
			},
			wantErr: "",
		},
		{
			name: "enabled with valid config passes",
			obs: &conf.Server_Observability{
				Enabled:            true,
				OtlpEndpoint:       "enterprise-collector:4317",
				OtlpProtocol:       "grpc",
				TracesSamplerRatio: 0.1,
			},
			wantErr: "",
		},
		{
			name: "enabled with empty endpoint fails",
			obs: &conf.Server_Observability{
				Enabled:      true,
				OtlpEndpoint: "",
			},
			wantErr: "endpoint is required",
		},
		{
			name: "enabled with unsupported protocol fails",
			obs: &conf.Server_Observability{
				Enabled:      true,
				OtlpEndpoint: "enterprise-collector:4317",
				OtlpProtocol: "kafka",
			},
			wantErr: "unsupported protocol",
		},
		{
			name: "ratio above 1 fails",
			obs: &conf.Server_Observability{
				Enabled:            true,
				OtlpEndpoint:       "enterprise-collector:4317",
				TracesSamplerRatio: 1.5,
			},
			wantErr: "traces_sampler_ratio must be in [0,1]",
		},
		{
			name: "ratio below 0 fails",
			obs: &conf.Server_Observability{
				Enabled:            true,
				OtlpEndpoint:       "enterprise-collector:4317",
				TracesSamplerRatio: -0.1,
			},
			wantErr: "traces_sampler_ratio must be in [0,1]",
		},
		{
			name: "sensitive header key is rejected case-insensitively",
			obs: &conf.Server_Observability{
				Enabled:      true,
				OtlpEndpoint: "enterprise-collector:4317",
				OtlpHeaders:  map[string]string{"Authorization": "Bearer x"},
			},
			wantErr: "sensitive header",
		},
		{
			name: "auth header scalar passes",
			obs: &conf.Server_Observability{
				Enabled:        true,
				OtlpEndpoint:   "enterprise-collector:4317",
				OtlpAuthHeader: "Bearer token",
			},
			wantErr: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateObservability(tt.obs)
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestValidateConfig_ObservabilityWired(t *testing.T) {
	cfg := validTestConfig()
	cfg.Server.Observability = &conf.Server_Observability{
		Enabled:      true,
		OtlpEndpoint: "",
	}

	err := ValidateConfig(cfg)
	require.ErrorContains(t, err, "server.observability")
	require.ErrorContains(t, err, "endpoint is required")
}

func TestValidateConfig_ObservabilityDisabledStillValid(t *testing.T) {
	cfg := validTestConfig()
	cfg.Server.Observability = &conf.Server_Observability{Enabled: false}

	require.NoError(t, ValidateConfig(cfg))
}

func TestValidateDebugConfigRequiresLoopback(t *testing.T) {
	cfg := validTestConfig()
	cfg.Server.DebugListenAddr = ":8081"

	require.ErrorContains(t, ValidateDebugConfig(cfg), "loopback")

	cfg.Server.DebugListenAddr = "127.0.0.1:8081"
	cfg.Server.ControlPlane = nil
	cfg.Server.RuntimeListenAddr = ""
	require.NoError(t, ValidateDebugConfig(cfg))
}

func validTestConfig() *conf.Bootstrap {
	return &conf.Bootstrap{
		Server: &conf.Server{
			RuntimeListenAddr: ":8080",
			DebugListenAddr:   "127.0.0.1:8081",
			ControlPlane: &conf.Server_ControlPlane{
				GrpcEndpoint: "enterprise.dify.local:9000",
				InnerSecret:  "test-inner-secret",
			},
			DslCache: &conf.Server_DSLCache{
				Dir: "/tmp/dsl",
			},
			PluginDaemon: &conf.Server_PluginDaemon{
				BaseUrl: "http://127.0.0.1:5002",
			},
			Runtime: &conf.Server_Runtime{
				MaxParallelLoads:     1,
				InflightRequestLimit: 1,
			},
			Advanced: &conf.Server_Advanced{
				Polling: &conf.Server_Advanced_Polling{
					ReconcileIntervalSec: 10,
				},
				Graphon: &conf.Server_Advanced_Graphon{
					PythonBin:        "/usr/bin/python3",
					ScriptPath:       "/app/hack/runtime/app-runner/graphon_runner_server.py",
					StartupTimeoutMs: 10000,
					CancelGraceMs:    5000,
					WorkerPoolSize:   1,
					SlimMode:         slimModeRemote,
				},
			},
		},
	}
}
