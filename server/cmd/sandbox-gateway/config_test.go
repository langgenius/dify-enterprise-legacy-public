package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/biz"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
)

type logRecord struct {
	Level string `json:"level"`
	Msg   string `json:"msg"`
}

func clearSandboxEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		key, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if strings.HasPrefix(key, "SANDBOX_") || strings.HasPrefix(key, "STORAGE_") {
			t.Setenv(key, "")
			require.NoError(t, os.Unsetenv(key))
		}
	}
}

func captureLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return logger, &buf
}

func parseLogRecords(t *testing.T, buf *bytes.Buffer) []logRecord {
	t.Helper()
	var records []logRecord
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var rec logRecord
		require.NoError(t, json.Unmarshal([]byte(line), &rec), "line: %s", line)
		records = append(records, rec)
	}
	return records
}

func loadTestYAML(t *testing.T, yamlContent string) *conf.Bootstrap {
	t.Helper()
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(cfgPath, []byte(yamlContent), 0o600))
	bc, cleanup, err := bootstrap.LoadConfig[conf.Bootstrap](cfgPath, bootstrap.WithEnvSource())
	require.NoError(t, err)
	t.Cleanup(cleanup)
	return bc
}

func TestInitAndValidateConfigDefaults(t *testing.T) {
	clearSandboxEnv(t)
	bc := &conf.Bootstrap{
		Server: &conf.Server{
			SandboxGateway: &conf.Server_SandboxGateway{},
		},
	}

	logger, buf := captureLogger()
	require.NoError(t, initAndValidateConfig(bc, logger))
	require.Empty(t, parseLogRecords(t, buf), "default config must not emit WARN logs")

	gw := bc.Server.SandboxGateway
	require.Equal(t, 30*time.Minute, gw.GetProvision().GetSandboxTtl().AsDuration())
	require.Equal(t, 6*time.Minute, gw.GetInactiveTtl().AsDuration())
	require.Equal(t, 30*time.Second, gw.GetReapInterval().AsDuration())
	require.Nil(t, gw.GetProvision().GetMaxHotLifetime())

	cold := gw.GetWorkspaceCold()
	require.NotNil(t, cold)
	require.Nil(t, cold.Enabled, "initAndValidateConfig must not mutate unset workspace_cold.enabled")
	require.Nil(t, cold.FailurePolicy, "initAndValidateConfig must not mutate unset workspace_cold.failure_policy")
	require.Nil(t, cold.MaxSizeBytes, "initAndValidateConfig must not mutate unset workspace_cold.max_size_bytes")
	require.Nil(t, cold.Timeout, "initAndValidateConfig must not mutate unset workspace_cold.timeout")
	require.Nil(t, cold.MaxConcurrent, "initAndValidateConfig must not mutate unset workspace_cold.max_concurrent")
	require.Nil(t, cold.RetentionTtl, "initAndValidateConfig must not mutate unset workspace_cold.retention_ttl")
	require.Nil(t, cold.OrphanSweepInterval, "initAndValidateConfig must not mutate unset workspace_cold.orphan_sweep_interval")
	require.Nil(t, cold.GetOss(), "initAndValidateConfig must not mutate unset workspace_cold.oss")
	require.Equal(t, biz.ColdFailurePolicyRetain, biz.ResolveWorkspaceColdFailurePolicy(gw))

	effective := biz.ResolveOSSColdConfig(gw)
	require.False(t, effective.Enabled)
	require.Equal(t, biz.DefaultColdKeyPrefix, effective.KeyPrefix)
	require.Equal(t, biz.DefaultColdMaxSize, effective.MaxSizeBytes)
	require.Equal(t, biz.DefaultColdTimeout, effective.Timeout)
	require.Equal(t, biz.DefaultColdMaxConcurrent, effective.MaxConcurrent)
	require.Equal(t, biz.DefaultSandboxTTL, effective.RetentionTTL)
	require.Equal(t, biz.DefaultColdOrphanSweepInterval, effective.OrphanSweepInterval)

	hs := gw.GetHomeSnapshot()
	require.NotNil(t, hs)
	require.True(t, hs.GetEnabled())
	require.Equal(t, "home-snapshots/", hs.GetKeyPrefix())
}

func TestInitAndValidateConfigDoesNotMutateUnsetOSSFields(t *testing.T) {
	clearSandboxEnv(t)
	bc := &conf.Bootstrap{
		Server: &conf.Server{
			SandboxGateway: &conf.Server_SandboxGateway{
				WorkspaceCold: &conf.Server_WorkspaceCold{
					Enabled: proto.Bool(true),
					Oss:     &conf.Server_WorkspaceColdOSS{},
				},
			},
		},
	}

	logger, _ := captureLogger()
	require.NoError(t, initAndValidateConfig(bc, logger))

	cold := bc.Server.SandboxGateway.GetWorkspaceCold()
	require.NotNil(t, cold.Enabled)
	require.True(t, *cold.Enabled)
	require.Nil(t, cold.FailurePolicy)
	require.Nil(t, cold.MaxSizeBytes)
	require.Nil(t, cold.Timeout)
	require.Nil(t, cold.MaxConcurrent)
	require.Nil(t, cold.RetentionTtl)
	require.Nil(t, cold.OrphanSweepInterval)
	require.NotNil(t, cold.Oss)
	require.Nil(t, cold.Oss.Storage)
	require.Nil(t, cold.Oss.KeyPrefix, "initAndValidateConfig must not mutate unset workspace_cold.oss.key_prefix")

	effective := biz.ResolveOSSColdConfig(bc.Server.SandboxGateway)
	require.Equal(t, biz.DefaultColdKeyPrefix, effective.KeyPrefix)
}

func TestInitAndValidateConfigPreservesExplicitColdValues(t *testing.T) {
	clearSandboxEnv(t)
	bc := &conf.Bootstrap{
		Server: &conf.Server{
			SandboxGateway: &conf.Server_SandboxGateway{
				InactiveTtl:  durationpb.New(45 * time.Minute),
				ReapInterval: durationpb.New(10 * time.Second),
				Provision: &conf.Server_SandboxProvision{
					SandboxTtl: durationpb.New(4 * time.Hour),
				},
				WorkspaceCold: &conf.Server_WorkspaceCold{
					Enabled:             proto.Bool(true),
					FailurePolicy:       proto.String("DELETE"),
					MaxSizeBytes:        proto.Int64(512 << 20),
					Timeout:             durationpb.New(90 * time.Second),
					MaxConcurrent:       proto.Int32(8),
					RetentionTtl:        durationpb.New(12 * time.Hour),
					OrphanSweepInterval: durationpb.New(20 * time.Minute),
					Oss: &conf.Server_WorkspaceColdOSS{
						KeyPrefix: proto.String("custom-cold"),
					},
				},
			},
		},
	}

	logger, buf := captureLogger()
	require.NoError(t, initAndValidateConfig(bc, logger))
	require.Empty(t, parseLogRecords(t, buf))

	gw := bc.Server.SandboxGateway
	require.Equal(t, 4*time.Hour, gw.GetProvision().GetSandboxTtl().AsDuration())
	require.Equal(t, 45*time.Minute, gw.GetInactiveTtl().AsDuration())
	require.Equal(t, 10*time.Second, gw.GetReapInterval().AsDuration())
	require.Equal(t, "DELETE", gw.GetWorkspaceCold().GetFailurePolicy())
	require.Equal(t, biz.ColdFailurePolicyDelete, biz.ResolveWorkspaceColdFailurePolicy(gw))
	require.Equal(t, "custom-cold/", gw.GetWorkspaceCold().GetOss().GetKeyPrefix())

	effective := biz.ResolveOSSColdConfig(gw)
	require.True(t, effective.Enabled)
	require.Equal(t, "custom-cold/", effective.KeyPrefix)
	require.Equal(t, int64(512<<20), effective.MaxSizeBytes)
	require.Equal(t, 90*time.Second, effective.Timeout)
	require.Equal(t, int32(8), effective.MaxConcurrent)
	require.Equal(t, 12*time.Hour, effective.RetentionTTL)
	require.Equal(t, 20*time.Minute, effective.OrphanSweepInterval)
}

func TestInitAndValidateConfigColdEnabledDefaults(t *testing.T) {
	clearSandboxEnv(t)
	t.Run("workspace_cold.enabled via config", func(t *testing.T) {
		bc := &conf.Bootstrap{
			Server: &conf.Server{
				SandboxGateway: &conf.Server_SandboxGateway{
					WorkspaceCold: &conf.Server_WorkspaceCold{
						Enabled: proto.Bool(true),
					},
				},
			},
		}
		logger, _ := captureLogger()
		require.NoError(t, initAndValidateConfig(bc, logger))

		gw := bc.Server.SandboxGateway
		require.True(t, biz.ResolveOSSColdConfig(gw).Enabled)
		require.Nil(t, gw.GetWorkspaceCold().GetOss())
		require.Equal(t, 2*time.Hour, gw.GetProvision().GetSandboxTtl().AsDuration())
		require.Equal(t, 15*time.Minute, gw.GetInactiveTtl().AsDuration())
	})

	t.Run("workspace_cold.enabled via env overrides false", func(t *testing.T) {
		t.Setenv(envColdEnabled, "true")
		bc := &conf.Bootstrap{
			Server: &conf.Server{
				SandboxGateway: &conf.Server_SandboxGateway{
					WorkspaceCold: &conf.Server_WorkspaceCold{
						Enabled: proto.Bool(false),
					},
				},
			},
		}
		logger, buf := captureLogger()
		require.NoError(t, initAndValidateConfig(bc, logger))
		require.Empty(t, parseLogRecords(t, buf))

		gw := bc.Server.SandboxGateway
		effective := biz.ResolveOSSColdConfig(gw)
		require.True(t, effective.Enabled)
		require.Nil(t, gw.GetWorkspaceCold().GetOss())
		require.Equal(t, 2*time.Hour, gw.GetProvision().GetSandboxTtl().AsDuration())
		require.Equal(t, 15*time.Minute, gw.GetInactiveTtl().AsDuration())
	})
}

func TestReferenceConfigYAMLLoadAndOverrides(t *testing.T) {
	clearSandboxEnv(t)
	configPath := filepath.Join("..", "..", "hack", "configs", "sandbox-gateway", "config.yaml")

	t.Run("default environment", func(t *testing.T) {
		bc, cleanup, err := bootstrap.LoadConfig[conf.Bootstrap](configPath, bootstrap.WithEnvSource())
		require.NoError(t, err)
		defer cleanup()

		logger, buf := captureLogger()
		require.NoError(t, initAndValidateConfig(bc, logger))
		require.Empty(t, parseLogRecords(t, buf), "default config.yaml startup must emit zero WARN logs")

		gw := bc.GetServer().GetSandboxGateway()
		require.NotNil(t, gw)
		require.Equal(t, "default", gw.GetNamespace())
		require.Equal(t, "dify-sandbox", gw.GetDefaultTemplate())
		require.Equal(t, 6*time.Minute, gw.GetInactiveTtl().AsDuration())
		require.Equal(t, 30*time.Second, gw.GetReapInterval().AsDuration())
		require.Equal(t, 30*time.Minute, gw.GetProvision().GetSandboxTtl().AsDuration())
		require.Nil(t, gw.GetProvision().GetMaxHotLifetime())
		require.Equal(t, int32(5004), gw.GetRuntime().GetPort())

		cold := gw.GetWorkspaceCold()
		require.NotNil(t, cold)
		require.NotNil(t, cold.Enabled)
		require.False(t, *cold.Enabled)
		require.Equal(t, "RETAIN", cold.GetFailurePolicy())
		require.Equal(t, biz.ColdFailurePolicyRetain, biz.ResolveWorkspaceColdFailurePolicy(gw))
		require.Equal(t, int64(1<<30), cold.GetMaxSizeBytes())
		require.Equal(t, 180*time.Second, cold.GetTimeout().AsDuration())
		require.Equal(t, int32(4), cold.GetMaxConcurrent())
		require.Nil(t, cold.RetentionTtl)
		require.Equal(t, 30*time.Minute, cold.GetOrphanSweepInterval().AsDuration())

		ossCfg := cold.GetOss()
		require.NotNil(t, ossCfg)
		require.Equal(t, "workspace-cold/", ossCfg.GetKeyPrefix())

		effective := biz.ResolveOSSColdConfig(gw)
		require.False(t, effective.Enabled)
		require.Equal(t, "workspace-cold/", effective.KeyPrefix)
		require.Equal(t, int64(1<<30), effective.MaxSizeBytes)
		require.Equal(t, 180*time.Second, effective.Timeout)
		require.Equal(t, int32(4), effective.MaxConcurrent)
		require.Equal(t, 30*time.Minute, effective.RetentionTTL)
		require.Equal(t, 30*time.Minute, effective.OrphanSweepInterval)
		require.True(t, gw.GetHomeSnapshot().GetEnabled())
	})

	t.Run("canonical env overrides including failure_policy and Go durations", func(t *testing.T) {
		t.Setenv(envColdEnabled, "true")
		t.Setenv(envColdFailurePolicy, "DELETE")
		t.Setenv(envColdOrphanSweepInterval, "15m")
		t.Setenv(envColdRetentionTTL, "168h")
		t.Setenv(envMaxHotLifetime, "6h")

		bc, cleanup, err := bootstrap.LoadConfig[conf.Bootstrap](configPath, bootstrap.WithEnvSource())
		require.NoError(t, err)
		defer cleanup()

		logger, buf := captureLogger()
		require.NoError(t, initAndValidateConfig(bc, logger))
		require.Empty(t, parseLogRecords(t, buf))

		gw := bc.GetServer().GetSandboxGateway()
		require.Equal(t, "DELETE", gw.GetWorkspaceCold().GetFailurePolicy())
		require.Equal(t, biz.ColdFailurePolicyDelete, biz.ResolveWorkspaceColdFailurePolicy(gw))

		effective := biz.ResolveOSSColdConfig(gw)
		require.True(t, effective.Enabled)
		require.Equal(t, 15*time.Minute, effective.OrphanSweepInterval)
		require.Equal(t, 168*time.Hour, effective.RetentionTTL)
		maxHot, ok := biz.EffectiveMaxHotLifetime(gw)
		require.True(t, ok)
		require.Equal(t, 6*time.Hour, maxHot)
	})
}

func TestFailurePolicyYAMLAndEnvValidation(t *testing.T) {
	clearSandboxEnv(t)

	t.Run("env RETAIN overrides YAML DELETE", func(t *testing.T) {
		t.Setenv(envColdFailurePolicy, " RETAIN ")
		bc := &conf.Bootstrap{
			Server: &conf.Server{
				SandboxGateway: &conf.Server_SandboxGateway{
					WorkspaceCold: &conf.Server_WorkspaceCold{
						FailurePolicy: proto.String("DELETE"),
					},
				},
			},
		}
		logger, _ := captureLogger()
		require.NoError(t, initAndValidateConfig(bc, logger))
		require.Equal(t, "RETAIN", bc.Server.SandboxGateway.GetWorkspaceCold().GetFailurePolicy())
		require.Equal(t, biz.ColdFailurePolicyRetain, biz.ResolveWorkspaceColdFailurePolicy(bc.Server.SandboxGateway))
	})

	t.Run("env DELETE overrides YAML RETAIN", func(t *testing.T) {
		t.Setenv(envColdFailurePolicy, " DELETE ")
		bc := &conf.Bootstrap{
			Server: &conf.Server{
				SandboxGateway: &conf.Server_SandboxGateway{
					WorkspaceCold: &conf.Server_WorkspaceCold{
						FailurePolicy: proto.String("RETAIN"),
					},
				},
			},
		}
		logger, _ := captureLogger()
		require.NoError(t, initAndValidateConfig(bc, logger))
		require.Equal(t, "DELETE", bc.Server.SandboxGateway.GetWorkspaceCold().GetFailurePolicy())
		require.Equal(t, biz.ColdFailurePolicyDelete, biz.ResolveWorkspaceColdFailurePolicy(bc.Server.SandboxGateway))
	})

	t.Run("YAML failure_policy valid values and unset loaded via bootstrap", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			yaml       string
			wantPtrNil bool
			wantPolicy biz.ColdFailurePolicy
		}{
			{
				name: "unset defaults to RETAIN",
				yaml: `server:
  sandbox_gateway:
    workspace_cold: {}
`,
				wantPtrNil: true,
				wantPolicy: biz.ColdFailurePolicyRetain,
			},
			{
				name: "explicit RETAIN",
				yaml: `server:
  sandbox_gateway:
    workspace_cold:
      failure_policy: "RETAIN"
`,
				wantPolicy: biz.ColdFailurePolicyRetain,
			},
			{
				name: "explicit DELETE",
				yaml: `server:
  sandbox_gateway:
    workspace_cold:
      failure_policy: "DELETE"
`,
				wantPolicy: biz.ColdFailurePolicyDelete,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				bc := loadTestYAML(t, tc.yaml)
				logger, _ := captureLogger()
				require.NoError(t, initAndValidateConfig(bc, logger))
				gw := bc.Server.SandboxGateway
				if tc.wantPtrNil {
					require.Nil(t, gw.GetWorkspaceCold().FailurePolicy)
				} else {
					require.NotNil(t, gw.GetWorkspaceCold().FailurePolicy)
					require.Equal(t, string(tc.wantPolicy), *gw.GetWorkspaceCold().FailurePolicy)
				}
				require.Equal(t, tc.wantPolicy, biz.ResolveWorkspaceColdFailurePolicy(gw))
			})
		}
	})

	t.Run("YAML invalid failure_policy fails fast via bootstrap.LoadConfig", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			yaml string
		}{
			{
				name: "unknown DROP",
				yaml: `server:
  sandbox_gateway:
    workspace_cold:
      failure_policy: "DROP"
`,
			},
			{
				name: "typo DELET",
				yaml: `server:
  sandbox_gateway:
    workspace_cold:
      failure_policy: "DELET"
`,
			},
			{
				name: "lowercase delete",
				yaml: `server:
  sandbox_gateway:
    workspace_cold:
      failure_policy: "delete"
`,
			},
			{
				name: "explicit empty string",
				yaml: `server:
  sandbox_gateway:
    workspace_cold:
      failure_policy: ""
`,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				bc := loadTestYAML(t, tc.yaml)
				require.Nil(t, bc.GetServer().GetSandboxGateway().GetWorkspaceCold().GetOss())
				logger, _ := captureLogger()
				err := initAndValidateConfig(bc, logger)
				require.ErrorContains(t, err, "workspace_cold.failure_policy must be RETAIN or DELETE")
			})
		}
	})
}

func TestTopLevelWorkspaceColdValidationRunsWhenOSSIsNil(t *testing.T) {
	clearSandboxEnv(t)

	yamlCases := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{
			name: "zero max_size_bytes with nil oss",
			yaml: `server:
  sandbox_gateway:
    workspace_cold:
      max_size_bytes: 0
`,
			wantErr: "workspace_cold.max_size_bytes must be greater than 0",
		},
		{
			name: "negative max_size_bytes with nil oss",
			yaml: `server:
  sandbox_gateway:
    workspace_cold:
      max_size_bytes: -1024
`,
			wantErr: "workspace_cold.max_size_bytes must be greater than 0",
		},
		{
			name: "zero timeout with nil oss",
			yaml: `server:
  sandbox_gateway:
    workspace_cold:
      timeout: "0s"
`,
			wantErr: "workspace_cold.timeout must be greater than 0",
		},
		{
			name: "negative timeout with nil oss",
			yaml: `server:
  sandbox_gateway:
    workspace_cold:
      timeout: "-5s"
`,
			wantErr: "workspace_cold.timeout must be greater than 0",
		},
		{
			name: "zero max_concurrent with nil oss",
			yaml: `server:
  sandbox_gateway:
    workspace_cold:
      max_concurrent: 0
`,
			wantErr: "workspace_cold.max_concurrent must be greater than 0",
		},
		{
			name: "negative max_concurrent with nil oss",
			yaml: `server:
  sandbox_gateway:
    workspace_cold:
      max_concurrent: -1
`,
			wantErr: "workspace_cold.max_concurrent must be greater than 0",
		},
		{
			name: "zero retention_ttl with nil oss",
			yaml: `server:
  sandbox_gateway:
    workspace_cold:
      retention_ttl: "0s"
`,
			wantErr: "workspace_cold.retention_ttl must be greater than 0",
		},
		{
			name: "negative retention_ttl with nil oss",
			yaml: `server:
  sandbox_gateway:
    workspace_cold:
      retention_ttl: "-60s"
`,
			wantErr: "workspace_cold.retention_ttl must be greater than 0",
		},
		{
			name: "zero orphan_sweep_interval with nil oss",
			yaml: `server:
  sandbox_gateway:
    workspace_cold:
      orphan_sweep_interval: "0s"
`,
			wantErr: "workspace_cold.orphan_sweep_interval must be greater than 0",
		},
		{
			name: "negative orphan_sweep_interval with nil oss",
			yaml: `server:
  sandbox_gateway:
    workspace_cold:
      orphan_sweep_interval: "-30s"
`,
			wantErr: "workspace_cold.orphan_sweep_interval must be greater than 0",
		},
	}

	for _, tc := range yamlCases {
		t.Run("yaml/"+tc.name, func(t *testing.T) {
			bc := loadTestYAML(t, tc.yaml)
			require.Nil(t, bc.GetServer().GetSandboxGateway().GetWorkspaceCold().GetOss())
			logger, _ := captureLogger()
			err := initAndValidateConfig(bc, logger)
			require.ErrorContains(t, err, tc.wantErr)
		})
	}

}

func TestWorkspaceColdOSSKeyPrefixYAMLValidation(t *testing.T) {
	clearSandboxEnv(t)
	for _, tc := range []struct {
		name   string
		prefix string
	}{
		{"empty", ""},
		{"whitespace", "   "},
		{"absolute", "/cold/"},
		{"parent traversal", "../cold/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bc := loadTestYAML(t, "server:\n  sandbox_gateway:\n    workspace_cold:\n      oss:\n        key_prefix: \""+tc.prefix+"\"\n")
			require.NotNil(t, bc.GetServer().GetSandboxGateway().GetWorkspaceCold().GetOss())
			logger, _ := captureLogger()
			err := initAndValidateConfig(bc, logger)
			require.ErrorContains(t, err, "workspace_cold.oss.key_prefix must be a non-empty relative object key prefix")
		})
	}
}

func TestNewEnvLookupValidValues(t *testing.T) {
	clearSandboxEnv(t)
	t.Setenv(envMaxHotLifetime, "6h")
	t.Setenv(envColdEnabled, "true")
	t.Setenv(envColdFailurePolicy, "DELETE")
	t.Setenv(envColdMaxSizeBytes, "2097152")
	t.Setenv(envColdTimeout, "45s")
	t.Setenv(envColdMaxConcurrent, "6")
	t.Setenv(envColdRetentionTTL, "24h")
	t.Setenv(envColdOrphanSweepInterval, "15m")
	t.Setenv(envColdOSSKeyPrefix, "oss-cold")

	bc := &conf.Bootstrap{
		Server: &conf.Server{
			SandboxGateway: &conf.Server_SandboxGateway{},
		},
	}
	logger, buf := captureLogger()
	require.NoError(t, initAndValidateConfig(bc, logger))
	require.Empty(t, parseLogRecords(t, buf))

	gw := bc.Server.SandboxGateway
	maxHot, ok := biz.EffectiveMaxHotLifetime(gw)
	require.True(t, ok)
	require.Equal(t, 6*time.Hour, maxHot)
	require.Equal(t, biz.ColdFailurePolicyDelete, biz.ResolveWorkspaceColdFailurePolicy(gw))

	effective := biz.ResolveOSSColdConfig(gw)
	require.True(t, effective.Enabled)
	require.Equal(t, "oss-cold/", effective.KeyPrefix)
	require.Equal(t, int64(2097152), effective.MaxSizeBytes)
	require.Equal(t, 45*time.Second, effective.Timeout)
	require.Equal(t, int32(6), effective.MaxConcurrent)
	require.Equal(t, 24*time.Hour, effective.RetentionTTL)
	require.Equal(t, 15*time.Minute, effective.OrphanSweepInterval)
}

func TestExplicitInvalidEnvFailsFast(t *testing.T) {
	clearSandboxEnv(t)
	cases := []struct {
		name    string
		env     string
		val     string
		wantErr string
	}{
		{"max_hot_lifetime empty", envMaxHotLifetime, "", "invalid SANDBOX_MAX_HOT_LIFETIME: empty duration"},
		{"max_hot_lifetime zero", envMaxHotLifetime, "0s", "provision.max_hot_lifetime must be greater than 0"},
		{"max_hot_lifetime negative", envMaxHotLifetime, "-1m", "provision.max_hot_lifetime must be greater than 0"},
		{"max_hot_lifetime bad", envMaxHotLifetime, "not-a-duration", "invalid SANDBOX_MAX_HOT_LIFETIME"},
		{"cold enabled invalid", envColdEnabled, "maybe", "invalid SANDBOX_WORKSPACE_COLD_ENABLED"},
		{"cold enabled empty", envColdEnabled, "", "invalid SANDBOX_WORKSPACE_COLD_ENABLED"},
		{"failure_policy empty", envColdFailurePolicy, "", "invalid SANDBOX_WORKSPACE_COLD_FAILURE_POLICY"},
		{"failure_policy whitespace", envColdFailurePolicy, "   ", "invalid SANDBOX_WORKSPACE_COLD_FAILURE_POLICY"},
		{"failure_policy lowercase", envColdFailurePolicy, "delete", "invalid SANDBOX_WORKSPACE_COLD_FAILURE_POLICY"},
		{"failure_policy unspecified", envColdFailurePolicy, "FAILURE_POLICY_UNSPECIFIED", "invalid SANDBOX_WORKSPACE_COLD_FAILURE_POLICY"},
		{"failure_policy unknown", envColdFailurePolicy, "DROP", "invalid SANDBOX_WORKSPACE_COLD_FAILURE_POLICY"},
		{"cold max_size zero", envColdMaxSizeBytes, "0", "workspace_cold.max_size_bytes must be greater than 0"},
		{"cold max_size negative", envColdMaxSizeBytes, "-5", "workspace_cold.max_size_bytes must be greater than 0"},
		{"cold max_size bad", envColdMaxSizeBytes, "abc", "invalid SANDBOX_WORKSPACE_COLD_MAX_SIZE_BYTES"},
		{"cold timeout zero", envColdTimeout, "0s", "workspace_cold.timeout must be greater than 0"},
		{"cold timeout negative", envColdTimeout, "-10s", "workspace_cold.timeout must be greater than 0"},
		{"cold max_concurrent zero", envColdMaxConcurrent, "0", "workspace_cold.max_concurrent must be greater than 0"},
		{"cold max_concurrent negative", envColdMaxConcurrent, "-2", "workspace_cold.max_concurrent must be greater than 0"},
		{"cold retention_ttl zero", envColdRetentionTTL, "0s", "workspace_cold.retention_ttl must be greater than 0"},
		{"cold retention_ttl empty", envColdRetentionTTL, "", "invalid SANDBOX_WORKSPACE_COLD_RETENTION_TTL: empty duration"},
		{"cold orphan_sweep_interval zero", envColdOrphanSweepInterval, "0s", "workspace_cold.orphan_sweep_interval must be greater than 0"},
		{"cold orphan_sweep_interval negative", envColdOrphanSweepInterval, "-5m", "workspace_cold.orphan_sweep_interval must be greater than 0"},
		{"oss key_prefix empty", envColdOSSKeyPrefix, "", "workspace_cold.oss.key_prefix must be a non-empty relative object key prefix"},
		{"oss key_prefix absolute", envColdOSSKeyPrefix, "/etc/cold", "workspace_cold.oss.key_prefix must be a non-empty relative object key prefix"},
		{"oss key_prefix parent", envColdOSSKeyPrefix, "../cold", "workspace_cold.oss.key_prefix must be a non-empty relative object key prefix"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(tc.env, tc.val)
			bc := &conf.Bootstrap{
				Server: &conf.Server{
					SandboxGateway: &conf.Server_SandboxGateway{},
				},
			}
			logger, _ := captureLogger()
			err := initAndValidateConfig(bc, logger)
			require.ErrorContains(t, err, tc.wantErr)
			if tc.env != envColdOSSKeyPrefix {
				require.Nil(t, bc.Server.SandboxGateway.GetWorkspaceCold().GetOss(),
					"top-level workspace_cold env validation must not allocate workspace_cold.oss")
			}
		})
	}
}

func TestLegacyNegativeTTLFailsFastAndZeroSentinelAllowed(t *testing.T) {
	clearSandboxEnv(t)
	t.Run("negative sandbox_ttl fails", func(t *testing.T) {
		bc := &conf.Bootstrap{
			Server: &conf.Server{
				SandboxGateway: &conf.Server_SandboxGateway{
					Provision: &conf.Server_SandboxProvision{
						SandboxTtl: durationpb.New(-time.Second),
					},
				},
			},
		}
		logger, _ := captureLogger()
		require.ErrorContains(t, initAndValidateConfig(bc, logger), "provision.sandbox_ttl")
	})

	t.Run("negative inactive_ttl fails", func(t *testing.T) {
		bc := &conf.Bootstrap{
			Server: &conf.Server{
				SandboxGateway: &conf.Server_SandboxGateway{
					InactiveTtl: durationpb.New(-time.Second),
				},
			},
		}
		logger, _ := captureLogger()
		require.ErrorContains(t, initAndValidateConfig(bc, logger), "inactive_ttl")
	})

	t.Run("zero sentinel selects defaults", func(t *testing.T) {
		bc := &conf.Bootstrap{
			Server: &conf.Server{
				SandboxGateway: &conf.Server_SandboxGateway{
					InactiveTtl: durationpb.New(0),
					Provision: &conf.Server_SandboxProvision{
						SandboxTtl: durationpb.New(0),
					},
				},
			},
		}
		logger, _ := captureLogger()
		require.NoError(t, initAndValidateConfig(bc, logger))
		require.Equal(t, 30*time.Minute, bc.Server.SandboxGateway.Provision.SandboxTtl.AsDuration())
		require.Equal(t, 6*time.Minute, bc.Server.SandboxGateway.InactiveTtl.AsDuration())
	})
}

func TestStartupWarnsWhenColdEnabledAndSandboxTTLNotGreaterThanInactiveTTL(t *testing.T) {
	clearSandboxEnv(t)
	t.Setenv(envColdEnabled, "true")
	bc := &conf.Bootstrap{
		Server: &conf.Server{
			SandboxGateway: &conf.Server_SandboxGateway{
				InactiveTtl: durationpb.New(30 * time.Minute),
				Provision: &conf.Server_SandboxProvision{
					SandboxTtl: durationpb.New(30 * time.Minute),
				},
			},
		},
	}
	logger, buf := captureLogger()
	require.NoError(t, initAndValidateConfig(bc, logger))

	records := parseLogRecords(t, buf)
	require.Len(t, records, 1)
	require.Equal(t, "WARN", records[0].Level)
	require.Contains(t, records[0].Msg, "provision.sandbox_ttl")
}
