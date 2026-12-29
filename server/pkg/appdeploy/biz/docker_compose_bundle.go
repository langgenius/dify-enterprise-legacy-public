package biz

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
)

const dockerComposeAppRunnerPort = int32(5001)

var dockerNetworkNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

type DockerComposeRuntimeSettings struct {
	Image                  string
	InnerSecret            string
	CodeExecutionEndpoint  string
	CodeExecutionAPIKey    string
	WorkerPoolSizeOverride int
	ReconcileIntervalSec   int
	PluginDaemonBaseURL    string
	DifyFileAPIBaseURL     string
	Observability          *AppRunnerConfigObservability
	SSRFProxy              appdeploy.SSRFProxy
}

type DockerComposeBundle struct {
	Filename    string
	Archive     []byte
	ComposeYAML string
	ConfigYAML  string
}

type DockerComposeBundleUsecase struct {
	environments  EnvironmentRepo
	registrations *RunnerRegistrationUsecase
	settings      DockerComposeRuntimeSettings
}

func NewDockerComposeBundleUsecase(
	environments EnvironmentRepo,
	registrations *RunnerRegistrationUsecase,
	settings DockerComposeRuntimeSettings,
) *DockerComposeBundleUsecase {
	return &DockerComposeBundleUsecase{
		environments:  environments,
		registrations: registrations,
		settings:      settings,
	}
}

func (uc *DockerComposeBundleUsecase) Create(ctx context.Context, environmentID uuid.UUID, dockerNetwork string) (*DockerComposeBundle, error) {
	dockerNetwork = strings.TrimSpace(dockerNetwork)
	if environmentID == uuid.Nil || !dockerNetworkNamePattern.MatchString(dockerNetwork) {
		return nil, ErrInvalidArgument
	}
	environment, err := uc.environments.Get(ctx, environmentID)
	if err != nil {
		return nil, err
	}
	if environment.Backend != appdeploy.EnvironmentBackendExternal || environment.Mode != appdeploy.EnvironmentModeShared {
		return nil, ErrRunnerRegistrationNotAllowed
	}

	serviceName := apprunnerroute.BuildAppRunnerServiceName(environment.ID)
	endpoint := fmt.Sprintf("%s:%d", serviceName, dockerComposeAppRunnerPort)
	registered, err := uc.registrations.IssueBundleRegistration(ctx, environment.ID, endpoint)
	if err != nil {
		return nil, err
	}

	return buildDockerComposeBundle(environment, registered, dockerNetwork, uc.settings)
}

func buildDockerComposeBundle(
	environment *Environment,
	registered *RegisteredRunner,
	dockerNetwork string,
	settings DockerComposeRuntimeSettings,
) (*DockerComposeBundle, error) {
	image := strings.TrimSpace(settings.Image)
	if image == "" || strings.TrimSpace(settings.InnerSecret) == "" || strings.TrimSpace(settings.CodeExecutionEndpoint) == "" || strings.TrimSpace(settings.CodeExecutionAPIKey) == "" {
		return nil, ErrRunnerControlNotConfigured
	}
	serviceName := apprunnerroute.BuildAppRunnerServiceName(environment.ID)
	configYAML, err := RenderAppRunnerConfigYAML(AppRunnerConfigOptions{
		GRPCEndpoint:              registered.ControlEndpoint,
		PluginDaemonBaseURL:       settings.PluginDaemonBaseURL,
		DifyFileAPIBaseURL:        settings.DifyFileAPIBaseURL,
		RuntimeListenAddr:         fmt.Sprintf(":%d", dockerComposeAppRunnerPort),
		CPU:                       environment.CPUPool,
		WorkerPoolSizeOverride:    settings.WorkerPoolSizeOverride,
		ReconcileIntervalSec:      settings.ReconcileIntervalSec,
		InnerSecretEnvPlaceholder: "${APP_RUNNER_INNER_SECRET:}",
		Observability:             settings.Observability,
		SSRFProxy:                 settings.SSRFProxy,
		SlimMode:                  "local",
	})
	if err != nil {
		return nil, err
	}
	composeYAML := renderDockerComposeYAML(serviceName, image, dockerNetwork, environment.CPUPool)
	envFile := strings.Join([]string{
		dotenvAssignment("APP_RUNNER_ID", registered.RunnerID.String()),
		dotenvAssignment("APP_RUNNER_INNER_SECRET", settings.InnerSecret),
		dotenvAssignment("APPRUNNER_CODE_EXECUTION_ENDPOINT", settings.CodeExecutionEndpoint),
		dotenvAssignment("APPRUNNER_CODE_EXECUTION_API_KEY", settings.CodeExecutionAPIKey),
	}, "\n") + "\n"
	archive, err := buildDockerComposeArchive(map[string]archiveFile{
		"compose.yaml":       {content: composeYAML, mode: 0o644},
		"config.yaml":        {content: configYAML, mode: 0o644},
		".env":               {content: envFile, mode: 0o600},
		"secrets/join-token": {content: registered.JoinToken + "\n", mode: 0o600},
	})
	if err != nil {
		return nil, err
	}
	return &DockerComposeBundle{
		Filename:    fmt.Sprintf("dify-app-runner-%s.tar.gz", environment.ID.String()[:8]),
		Archive:     archive,
		ComposeYAML: composeYAML,
		ConfigYAML:  configYAML,
	}, nil
}

func renderDockerComposeYAML(serviceName, image, dockerNetwork string, cpu appdeploy.MilliCPU) string {
	return fmt.Sprintf(`services:
  %[1]s:
    image: %[2]s
    container_name: %[1]s
    restart: unless-stopped
    deploy:
      resources:
        limits:
          cpus: %[4]s
    command:
      - /app/app-runner
      - server
      - start
      - --conf
      - /etc/dify-app-runner/config.yaml
    env_file:
      - ./.env
    environment:
      APP_RUNNER_CONTROL_JOIN_TOKEN_FILE: /run/secrets/app_runner_join_token
    configs:
      - source: app_runner_config
        target: /etc/dify-app-runner/config.yaml
    secrets:
      - app_runner_join_token
    networks:
      dify_gateway:
        aliases:
          - %[1]s

configs:
  app_runner_config:
    file: ./config.yaml

secrets:
  app_runner_join_token:
    file: ./secrets/join-token

networks:
  dify_gateway:
    external: true
    name: %[3]s
`, serviceName, strconv.Quote(image), strconv.Quote(dockerNetwork), strconv.Quote(formatCPUInCores(cpu)))
}

func formatCPUInCores(cpu appdeploy.MilliCPU) string {
	whole := cpu / appdeploy.MilliCPUPerCore
	fraction := cpu % appdeploy.MilliCPUPerCore
	if fraction == 0 {
		return strconv.FormatInt(int64(whole), 10)
	}
	return strings.TrimRight(fmt.Sprintf("%d.%03d", whole, fraction), "0")
}

func dotenvAssignment(name, value string) string {
	return name + "=" + strconv.Quote(value)
}

type archiveFile struct {
	content string
	mode    int64
}

func buildDockerComposeArchive(files map[string]archiveFile) ([]byte, error) {
	var output bytes.Buffer
	gzipWriter, err := gzip.NewWriterLevel(&output, gzip.BestCompression)
	if err != nil {
		return nil, fmt.Errorf("create docker compose archive compressor: %w", err)
	}
	tarWriter := tar.NewWriter(gzipWriter)
	paths := []string{"compose.yaml", "config.yaml", ".env", "secrets/join-token"}
	for _, path := range paths {
		file := files[path]
		header := &tar.Header{
			Name:    filepath.ToSlash(path),
			Mode:    file.mode,
			Size:    int64(len(file.content)),
			ModTime: time.Unix(0, 0).UTC(),
		}
		if err := tarWriter.WriteHeader(header); err != nil {
			return nil, fmt.Errorf("write docker compose archive header %s: %w", path, err)
		}
		if _, err := tarWriter.Write([]byte(file.content)); err != nil {
			return nil, fmt.Errorf("write docker compose archive file %s: %w", path, err)
		}
	}
	if err := tarWriter.Close(); err != nil {
		return nil, fmt.Errorf("close docker compose archive: %w", err)
	}
	if err := gzipWriter.Close(); err != nil {
		return nil, fmt.Errorf("close docker compose archive compressor: %w", err)
	}
	return output.Bytes(), nil
}
