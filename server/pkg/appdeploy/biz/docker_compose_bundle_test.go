package biz

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

func TestBuildDockerComposeBundle(t *testing.T) {
	environmentID := uuid.MustParse("12345678-aaaa-bbbb-cccc-111111111111")
	runnerID := uuid.MustParse("87654321-aaaa-bbbb-cccc-111111111111")
	bundle, err := buildDockerComposeBundle(
		&Environment{
			ID:      environmentID,
			Mode:    appdeploy.EnvironmentModeShared,
			Backend: appdeploy.EnvironmentBackendExternal,
			CPUPool: mustMilliCPU(2),
		},
		&RegisteredRunner{
			RunnerID:        runnerID,
			JoinToken:       "dify_runner_join.v1.runner.secret",
			ControlEndpoint: "grpcs://enterprise.example.com:443",
		},
		"dify_default",
		DockerComposeRuntimeSettings{
			Image:                 "langgenius/dify-app-runner:1.0.0",
			InnerSecret:           "global-inner-secret",
			CodeExecutionEndpoint: "http://dify-sandbox:8194",
			CodeExecutionAPIKey:   "sandbox-key",
			ReconcileIntervalSec:  10,
		},
	)
	require.NoError(t, err)
	require.Equal(t, "dify-app-runner-12345678.tar.gz", bundle.Filename)
	require.Contains(t, bundle.ComposeYAML, "APP_RUNNER_CONTROL_JOIN_TOKEN_FILE: /run/secrets/app_runner_join_token")
	require.Contains(t, bundle.ComposeYAML, `name: "dify_default"`)
	require.Contains(t, bundle.ComposeYAML, "        limits:\n          cpus: \"2\"")
	require.NotContains(t, bundle.ComposeYAML, "dify_runner_join")
	require.Contains(t, bundle.ConfigYAML, `inner_secret: ${APP_RUNNER_INNER_SECRET:}`)
	require.Contains(t, bundle.ConfigYAML, `runtime_listen_addr: :5001`)
	require.Contains(t, bundle.ConfigYAML, `reconcile_interval_sec: 10`)
	require.Contains(t, bundle.ConfigYAML, `slim_mode: local`)
	require.Contains(t, bundle.ConfigYAML, `slim_binary: /app/hack/runtime/app-runner/slim`)
	require.Contains(t, bundle.ConfigYAML, `slim_plugin_dir: /app/hack/runtime/app-runner/.slim/plugins`)

	files := readDockerComposeArchive(t, bundle.Archive)
	require.Equal(t, []string{"compose.yaml", "config.yaml", ".env", "secrets/join-token"}, files.paths)
	require.Contains(t, files.content[".env"], `APP_RUNNER_INNER_SECRET="global-inner-secret"`)
	require.Contains(t, files.content[".env"], `APP_RUNNER_ID="87654321-aaaa-bbbb-cccc-111111111111"`)
	require.Contains(t, files.content["secrets/join-token"], "dify_runner_join.v1.runner.secret")
	require.EqualValues(t, 0o600, files.modes[".env"])
	require.EqualValues(t, 0o600, files.modes["secrets/join-token"])
}

func TestRenderDockerComposeYAMLFormatsFractionalCPULimit(t *testing.T) {
	composeYAML := renderDockerComposeYAML("app-runner", "langgenius/dify-app-runner:1.0.0", "dify_default", 1500)

	require.Contains(t, composeYAML, `cpus: "1.5"`)
	require.Equal(t, "0.125", formatCPUInCores(125))
}

func TestDockerComposeArchiveIsDeterministic(t *testing.T) {
	files := map[string]archiveFile{
		"compose.yaml":       {content: "compose", mode: 0o644},
		"config.yaml":        {content: "config", mode: 0o644},
		".env":               {content: "env", mode: 0o600},
		"secrets/join-token": {content: "token", mode: 0o600},
	}
	first, err := buildDockerComposeArchive(files)
	require.NoError(t, err)
	second, err := buildDockerComposeArchive(files)
	require.NoError(t, err)
	require.Equal(t, first, second)
}

type dockerComposeArchiveFiles struct {
	paths   []string
	content map[string]string
	modes   map[string]int64
}

func readDockerComposeArchive(t *testing.T, data []byte) dockerComposeArchiveFiles {
	t.Helper()
	gzipReader, err := gzip.NewReader(bytes.NewReader(data))
	require.NoError(t, err)
	defer gzipReader.Close()
	tarReader := tar.NewReader(gzipReader)
	result := dockerComposeArchiveFiles{content: map[string]string{}, modes: map[string]int64{}}
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		content, err := io.ReadAll(tarReader)
		require.NoError(t, err)
		result.paths = append(result.paths, header.Name)
		result.content[header.Name] = string(content)
		result.modes[header.Name] = header.Mode
	}
	return result
}
