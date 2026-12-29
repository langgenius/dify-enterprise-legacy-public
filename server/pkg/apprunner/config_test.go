package apprunner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/app-runner-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
)

const telemetryLogsStdoutEnabledEnv = "APP_RUNNER_TELEMETRY_LOGS_STDOUT_ENABLED"

func TestAppRunnerConfigDefaultsTelemetryLogsStdoutToEnabled(t *testing.T) {
	unsetEnvironment(t, telemetryLogsStdoutEnabledEnv)

	cfg := loadAppRunnerConfig(t)

	require.True(t, cfg.GetServer().GetObservability().GetTelemetryLogsStdoutEnabled())
}

func TestAppRunnerConfigDisablesTelemetryLogsStdoutFromEnvironment(t *testing.T) {
	t.Setenv(telemetryLogsStdoutEnabledEnv, "false")

	cfg := loadAppRunnerConfig(t)

	require.False(t, cfg.GetServer().GetObservability().GetTelemetryLogsStdoutEnabled())
}

func loadAppRunnerConfig(t *testing.T) *conf.Bootstrap {
	t.Helper()
	path := filepath.Join("..", "..", "hack", "configs", "app-runner", "config.yaml")
	cfg, cleanup, err := bootstrap.LoadConfig[conf.Bootstrap](path, bootstrap.WithEnvSource())
	require.NoError(t, err)
	t.Cleanup(cleanup)
	return cfg
}

func TestAbsolutizeConfigPathsResolvesGraphonPathsFromConfigFile(t *testing.T) {
	configDir := t.TempDir()
	cfg := &conf.Bootstrap{
		Server: &conf.Server{
			Advanced: &conf.Server_Advanced{
				Graphon: &conf.Server_Advanced_Graphon{
					PythonBin:     "../graphon/.venv/bin/python",
					ScriptPath:    "../runtime/graphon_runner_server.py",
					SourceDir:     "../graphon",
					SlimBinary:    "../plugin-daemon/bin/slim",
					SlimPluginDir: "../plugins",
				},
			},
		},
	}

	require.NoError(t, AbsolutizeConfigPaths(cfg, filepath.Join(configDir, "config.yaml")))

	require.Equal(t, filepath.Clean(filepath.Join(configDir, "../graphon/.venv/bin/python")), cfg.Server.Advanced.Graphon.PythonBin)
	require.Equal(t, filepath.Clean(filepath.Join(configDir, "../runtime/graphon_runner_server.py")), cfg.Server.Advanced.Graphon.ScriptPath)
	require.Equal(t, filepath.Clean(filepath.Join(configDir, "../graphon")), cfg.Server.Advanced.Graphon.SourceDir)
	require.Equal(t, filepath.Clean(filepath.Join(configDir, "../plugin-daemon/bin/slim")), cfg.Server.Advanced.Graphon.SlimBinary)
	require.Equal(t, filepath.Clean(filepath.Join(configDir, "../plugins")), cfg.Server.Advanced.Graphon.SlimPluginDir)
}

func TestAbsolutizeConfigPathsKeepsAbsoluteGraphonScriptPath(t *testing.T) {
	cfg := &conf.Bootstrap{
		Server: &conf.Server{
			Advanced: &conf.Server_Advanced{
				Graphon: &conf.Server_Advanced_Graphon{
					ScriptPath: "/app/hack/runtime/app-runner/graphon_runner_server.py",
				},
			},
		},
	}

	require.NoError(t, AbsolutizeConfigPaths(cfg, filepath.Join(t.TempDir(), "config.yaml")))

	require.Equal(t, "/app/hack/runtime/app-runner/graphon_runner_server.py", cfg.Server.Advanced.Graphon.ScriptPath)
}

func TestAbsolutizeConfigPathsResolvesRelativeConfigPathFromWorkingDirectory(t *testing.T) {
	workingDir := t.TempDir()
	t.Chdir(workingDir)
	cfg := &conf.Bootstrap{
		Server: &conf.Server{
			Advanced: &conf.Server_Advanced{
				Graphon: &conf.Server_Advanced_Graphon{
					ScriptPath: "../../runtime/graphon_runner_server.py",
				},
			},
		},
	}

	require.NoError(t, AbsolutizeConfigPaths(cfg, "./configs/app-runner/config.yaml"))

	require.Equal(t, filepath.Join(workingDir, "runtime/graphon_runner_server.py"), cfg.Server.Advanced.Graphon.ScriptPath)
}

func TestAppDeployClientConfigUsesConfiguredToken(t *testing.T) {
	unsetJoinTokenEnvironment(t)
	cfg := clientConfigTestServer()
	cfg.ControlPlane.JoinToken = " configured-token "

	got, err := AppDeployClientConfig(cfg)

	require.NoError(t, err)
	require.Equal(t, "configured-token", got.JoinToken)
	require.Empty(t, got.JoinTokenFile)
}

func TestAppDeployClientConfigUsesEnvironmentToken(t *testing.T) {
	unsetJoinTokenEnvironment(t)
	t.Setenv(appRunnerControlJoinTokenEnv, " environment-token ")

	got, err := AppDeployClientConfig(clientConfigTestServer())

	require.NoError(t, err)
	require.Equal(t, "environment-token", got.JoinToken)
	require.Empty(t, got.JoinTokenFile)
}

func TestAppDeployClientConfigPassesTokenFileToClient(t *testing.T) {
	unsetJoinTokenEnvironment(t)
	t.Setenv(appRunnerControlJoinTokenFileEnv, " /run/secrets/app-runner ")

	got, err := AppDeployClientConfig(clientConfigTestServer())

	require.NoError(t, err)
	require.Empty(t, got.JoinToken)
	require.Equal(t, "/run/secrets/app-runner", got.JoinTokenFile)
}

func TestAppDeployClientConfigRejectsConflictingSources(t *testing.T) {
	unsetJoinTokenEnvironment(t)
	t.Setenv(appRunnerControlJoinTokenEnv, "environment-token")
	cfg := clientConfigTestServer()
	cfg.ControlPlane.JoinToken = "configured-token"

	_, err := AppDeployClientConfig(cfg)

	require.EqualError(t, err, "exactly one join token source is required")
}

func TestAppDeployClientConfigRejectsEmptyEnvironmentSource(t *testing.T) {
	unsetJoinTokenEnvironment(t)
	t.Setenv(appRunnerControlJoinTokenEnv, "")

	_, err := AppDeployClientConfig(clientConfigTestServer())

	require.EqualError(t, err, "join token is empty")
}

func clientConfigTestServer() *conf.Server {
	return &conf.Server{
		ControlPlane: &conf.Server_ControlPlane{GrpcEndpoint: "http://enterprise:9000"},
	}
}

func unsetJoinTokenEnvironment(t *testing.T) {
	t.Helper()
	for _, key := range []string{appRunnerControlJoinTokenEnv, appRunnerControlJoinTokenFileEnv} {
		unsetEnvironment(t, key)
	}
}

func unsetEnvironment(t *testing.T, key string) {
	t.Helper()
	value, ok := os.LookupEnv(key)
	require.NoError(t, os.Unsetenv(key))
	t.Cleanup(func() {
		if ok {
			_ = os.Setenv(key, value)
			return
		}
		_ = os.Unsetenv(key)
	})
}
