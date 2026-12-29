package k8s

import (
	"os"
	"path/filepath"
	"testing"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
)

func TestEnterpriseConfigLoadsAppRunnerProvisioningFields(t *testing.T) {
	t.Setenv("APP_RUNNER_IMAGE_PULL_SECRETS", "image-repo-secret,image-repo-secret-docker")
	t.Setenv("APP_RUNNER_PLUGIN_DAEMON_ENDPOINT", "http://dify-plugin-daemon-svc.dify.svc:5002")
	t.Setenv("APP_RUNNER_CODE_EXECUTION_ENDPOINT", "http://dify-sandbox-svc:8194")
	t.Setenv("APP_RUNNER_CODE_EXECUTION_API_KEY", "sandbox-key")
	t.Setenv("SSRF_PROXY_HTTP_URL", "http://ssrf-proxy:3128")
	t.Setenv("APP_RUNNER_OTEL_ENDPOINT", "http://otel-collector:4317")
	t.Setenv("APP_DEPLOY_CLUSTER_ROLE_ENABLED", "true")
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(`
server:
  app_runner:
    image: registry.example.com/app-runner:latest
    control_signing_key: signing-secret
    control_endpoint: grpcs://control.example.com:443
    worker_pool_size: 48
    reconcile_interval_sec: 10
    image_pull_secrets: ${APP_RUNNER_IMAGE_PULL_SECRETS:}
    plugin_daemon_endpoint: ${APP_RUNNER_PLUGIN_DAEMON_ENDPOINT:}
    code_execution_endpoint: ${APP_RUNNER_CODE_EXECUTION_ENDPOINT:}
    code_execution_api_key: ${APP_RUNNER_CODE_EXECUTION_API_KEY:}
    ssrf_proxy:
      http_url: ${SSRF_PROXY_HTTP_URL:}
    observability:
      otlp_endpoint: ${APP_RUNNER_OTEL_ENDPOINT:}
      traces_sampler_ratio: 1.0
  app_deploy:
    cluster_role_enabled: ${APP_DEPLOY_CLUSTER_ROLE_ENABLED:false}
`), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	bc, cleanup, err := bootstrap.LoadConfig[conf.Bootstrap](path, bootstrap.WithEnvSource())
	if err != nil {
		t.Fatalf("LoadConfig[conf.Bootstrap]: %v", err)
	}
	defer cleanup()

	runner := bc.GetServer().GetAppRunner()
	if got := runner.GetImage(); got != "registry.example.com/app-runner:latest" {
		t.Errorf("Image = %q", got)
	}
	if got := runner.GetControlSigningKey(); got != "signing-secret" {
		t.Errorf("ControlSigningKey = %q", got)
	}
	if got := runner.GetControlEndpoint(); got != "grpcs://control.example.com:443" {
		t.Errorf("ControlEndpoint = %q", got)
	}
	if got := runner.GetWorkerPoolSize(); got != 48 {
		t.Errorf("WorkerPoolSize = %d", got)
	}
	if got := runner.GetReconcileIntervalSec(); got != testReconcileIntervalSec {
		t.Errorf("ReconcileIntervalSec = %d", got)
	}
	if got := runner.GetImagePullSecrets(); got != "image-repo-secret,image-repo-secret-docker" {
		t.Errorf("ImagePullSecrets = %q", got)
	}
	if got := runner.GetPluginDaemonEndpoint(); got != "http://dify-plugin-daemon-svc.dify.svc:5002" {
		t.Errorf("PluginDaemonEndpoint = %q", got)
	}
	if got := runner.GetCodeExecutionEndpoint(); got != "http://dify-sandbox-svc:8194" {
		t.Errorf("CodeExecutionEndpoint = %q", got)
	}
	if got := runner.GetCodeExecutionApiKey(); got != "sandbox-key" {
		t.Errorf("CodeExecutionApiKey = %q", got)
	}
	if got := runner.GetSsrfProxy().GetHttpUrl(); got != "http://ssrf-proxy:3128" {
		t.Errorf("SSRFProxy.HTTPURL = %q", got)
	}
	if got := runner.GetObservability().GetOtlpEndpoint(); got != "http://otel-collector:4317" {
		t.Errorf("Observability.OTLPEndpoint = %q", got)
	}
	if !bc.GetServer().GetAppDeploy().GetClusterRoleEnabled() {
		t.Error("ClusterRoleEnabled = false, want true")
	}
}

func TestNewBackendProvisioner(t *testing.T) {
	server := &conf.Server{
		Dify: &conf.Server_Dify{ApiKey: "plugin-daemon-key"},
		AppRunner: &conf.Server_AppRunner{
			Image:                 "registry.example.com/app-runner:latest",
			ControlSigningKey:     "signing-secret",
			ControlEndpoint:       "grpcs://control.example.com:443",
			ImagePullSecrets:      "image-repo-secret, image-repo-secret-docker",
			CodeExecutionEndpoint: "http://dify-sandbox-svc:8194",
			CodeExecutionApiKey:   "sandbox-key",
			WorkerPoolSize:        48,
			ReconcileIntervalSec:  testReconcileIntervalSec,
			PluginDaemonEndpoint:  "http://dify-plugin-daemon-svc.dify.svc:5002",
		},
	}

	runtimeConfig, err := NewAppRunnerRuntimeConfig(server)
	if err != nil {
		t.Fatalf("NewAppRunnerRuntimeConfig: %v", err)
	}
	provisioner := newBackendProvisionerForTest(
		NewProbeClientFactory(),
		runtimeConfig,
		nil,
		newFakeRunnerJoinTokens(),
	)
	if provisioner.Backend() != appdeploy.EnvironmentBackendKubernetes {
		t.Errorf("backend = %q, want k8s", provisioner.Backend())
	}
	got := provisioner.runtime.ImagePullSecrets
	if len(got) != 2 || got[0] != "image-repo-secret" || got[1] != "image-repo-secret-docker" {
		t.Fatalf("imagePullSecrets = %+v, want two trimmed names", got)
	}
	if got := provisioner.runtime.PluginDaemonEndpoint; got != "http://dify-plugin-daemon-svc.dify.svc:5002" {
		t.Errorf("PluginDaemonEndpoint = %q", got)
	}
	if got := provisioner.runtime.PluginDaemonKey; got != "plugin-daemon-key" {
		t.Errorf("PluginDaemonKey = %q", got)
	}
}
