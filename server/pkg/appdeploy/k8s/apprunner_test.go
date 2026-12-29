package k8s

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func findEnv(env []corev1.EnvVar, name string) *corev1.EnvVar {
	for i := range env {
		if env[i].Name == name {
			return &env[i]
		}
	}
	return nil
}

func baseAppRunnerSpec() AppRunnerApplySpec {
	runnerID := uuid.NewString()
	return AppRunnerApplySpec{
		Name:      "app-runner-env",
		RunnerID:  runnerID,
		Namespace: "ns",
		Labels: map[string]string{
			appRunnerLabelApp:           appRunnerLabelAppValue,
			appRunnerLabelEnvironmentID: "env-1",
			appRunnerLabelRunnerID:      runnerID,
		},
		Annotations:          map[string]string{"appdeploy.dify.ai/environment-name": "生产环境"},
		Image:                "img",
		Port:                 5001,
		JoinToken:            "join-token",
		PluginDaemonEndpoint: "http://dify-plugin-daemon-svc.dify.svc:5002",
		PluginDaemonKey:      "plugin-daemon-key",
		CPU:                  6 * appdeploy.MilliCPUPerCore,
		CodeExecution:        testAppRunnerCodeExecutionSpec(),
		Mode:                 appdeploy.EnvironmentModeShared,
	}
}

func TestCopyStringMapPreservesNilAsEmptyAndDoesNotAlias(t *testing.T) {
	empty := copyStringMap(nil)
	if empty == nil || len(empty) != 0 {
		t.Fatalf("copyStringMap(nil) = %#v, want non-nil empty map", empty)
	}

	original := map[string]string{"key": "value"}
	copied := copyStringMap(original)
	copied["key"] = "changed"
	if original["key"] != "value" {
		t.Fatalf("copyStringMap aliases input: original = %#v", original)
	}
}

func testAppRunnerCodeExecutionSpec() *AppRunnerCodeExecutionSpec {
	return &AppRunnerCodeExecutionSpec{
		Endpoint: "http://dify-sandbox-svc:8194",
		APIKey:   "sandbox-key",
	}
}

func mustNewAppRunnerK8sResources(t *testing.T, spec AppRunnerApplySpec) appRunnerK8sResources {
	t.Helper()
	if spec.ConfigYAML == "" {
		options := biz.AppRunnerConfigOptions{
			GRPCEndpoint:           "grpc.example:443",
			PluginDaemonBaseURL:    "http://plugin-daemon:5002",
			RuntimeListenAddr:      ":5001",
			CPU:                    spec.CPU,
			WorkerPoolSizeOverride: spec.WorkerPoolSizeOverride,
			ReconcileIntervalSec:   testReconcileIntervalSec,
		}
		if spec.InnerSecret != "" {
			options.InnerSecretEnvPlaceholder = "${APP_RUNNER_INNER_SECRET:}"
		}
		if observability := spec.Observability; observability != nil {
			options.Observability = &biz.AppRunnerConfigObservability{
				Enabled:            observability.Enabled,
				OTLPEndpoint:       observability.OTLPEndpoint,
				OTLPProtocol:       observability.OTLPProtocol,
				TracesSamplerRatio: observability.TracesSamplerRatio,
				IncludeContent:     observability.IncludeContent,
			}
			if observability.OTLPAuthHeader != "" {
				options.Observability.OTLPAuthHeader = "${APP_RUNNER_OTLP_AUTH:}"
			}
		}
		configYAML, err := biz.RenderAppRunnerConfigYAML(options)
		if err != nil {
			t.Fatalf("render app-runner config: %v", err)
		}
		spec.ConfigYAML = configYAML
	}
	res, err := newAppRunnerK8sResources(spec)
	if err != nil {
		t.Fatalf("newAppRunnerK8sResources: %v", err)
	}
	return res
}

func TestNewAppRunnerK8sResources_OmitsImagePullSecretsWhenUnset(t *testing.T) {
	spec := baseAppRunnerSpec()
	res := mustNewAppRunnerK8sResources(t, spec)
	if got := res.Deployment.Spec.Template.Spec.ImagePullSecrets; len(got) != 0 {
		t.Fatalf("ImagePullSecrets = %+v, want empty", got)
	}
}

func TestNewAppRunnerK8sResourcesInjectsRunnerIdentity(t *testing.T) {
	spec := baseAppRunnerSpec()
	container := mustNewAppRunnerK8sResources(t, spec).Deployment.Spec.Template.Spec.Containers[0]
	runnerID := findEnv(container.Env, appRunnerIDEnvName)
	require.NotNil(t, runnerID)
	require.Equal(t, spec.RunnerID, runnerID.Value)
}

func TestNewAppRunnerK8sResourcesRejectsInvalidRunnerIdentity(t *testing.T) {
	spec := baseAppRunnerSpec()
	spec.RunnerID = "not-a-uuid"
	spec.ConfigYAML = "server: {}\n"
	_, err := newAppRunnerK8sResources(spec)
	require.ErrorContains(t, err, "runner id is invalid")
}

func TestNewAppRunnerK8sResources_SetsImagePullSecrets(t *testing.T) {
	spec := baseAppRunnerSpec()
	spec.ImagePullSecrets = []string{"image-repo-secret", "image-repo-secret-docker"}

	res := mustNewAppRunnerK8sResources(t, spec)
	got := res.Deployment.Spec.Template.Spec.ImagePullSecrets
	if len(got) != 2 {
		t.Fatalf("len(ImagePullSecrets) = %d, want 2: %+v", len(got), got)
	}
	if got[0].Name != "image-repo-secret" {
		t.Errorf("ImagePullSecrets[0].Name = %q, want image-repo-secret", got[0].Name)
	}
	if got[1].Name != "image-repo-secret-docker" {
		t.Errorf("ImagePullSecrets[1].Name = %q, want image-repo-secret-docker", got[1].Name)
	}
}

func TestNewAppRunnerK8sResources_PropagatesAnnotations(t *testing.T) {
	spec := baseAppRunnerSpec()
	res := mustNewAppRunnerK8sResources(t, spec)

	want := spec.Annotations["appdeploy.dify.ai/environment-name"]
	if got := res.ConfigMap.Annotations["appdeploy.dify.ai/environment-name"]; got != want {
		t.Fatalf("configmap annotation = %q, want %q", got, want)
	}
	if got := res.Secret.Annotations["appdeploy.dify.ai/environment-name"]; got != want {
		t.Fatalf("secret annotation = %q, want %q", got, want)
	}
	if got := res.Deployment.Annotations["appdeploy.dify.ai/environment-name"]; got != want {
		t.Fatalf("deployment annotation = %q, want %q", got, want)
	}
	if _, ok := res.Deployment.Spec.Template.Annotations["appdeploy.dify.ai/environment-name"]; ok {
		t.Fatal("environment-name annotation must not be placed on pod template")
	}
	if got := res.Service.Annotations["appdeploy.dify.ai/environment-name"]; got != want {
		t.Fatalf("service annotation = %q, want %q", got, want)
	}
}

func TestNewAppRunnerK8sResources_SelectorUsesRunnerIdentity(t *testing.T) {
	spec := baseAppRunnerSpec()
	spec.Labels["appdeploy.dify.ai/environment-mode"] = "shared"
	spec.Labels["example.com/team"] = "platform"

	res := mustNewAppRunnerK8sResources(t, spec)

	want := map[string]string{appRunnerLabelRunnerID: spec.Labels[appRunnerLabelRunnerID]}
	if got := res.Deployment.Spec.Selector.MatchLabels; len(got) != len(want) {
		t.Fatalf("deployment selector = %+v, want %+v", got, want)
	}
	for k, v := range want {
		if got := res.Deployment.Spec.Selector.MatchLabels[k]; got != v {
			t.Fatalf("deployment selector %s = %q, want %q", k, got, v)
		}
		if got := res.Service.Spec.Selector[k]; got != v {
			t.Fatalf("service selector %s = %q, want %q", k, got, v)
		}
	}
	if _, ok := res.Deployment.Spec.Selector.MatchLabels["appdeploy.dify.ai/environment-mode"]; ok {
		t.Fatal("environment-mode must not enter deployment selector")
	}
	if _, ok := res.Service.Spec.Selector["example.com/team"]; ok {
		t.Fatal("non-identity labels must not enter service selector")
	}
	if got := res.Deployment.Spec.Template.Labels["appdeploy.dify.ai/environment-mode"]; got != "shared" {
		t.Fatalf("pod label environment-mode = %q, want shared", got)
	}
}

func TestNewAppRunnerK8sResources_SetsCPURequestAndLimit(t *testing.T) {
	spec := baseAppRunnerSpec()
	res := mustNewAppRunnerK8sResources(t, spec)
	container := res.Deployment.Spec.Template.Spec.Containers[0]

	request := container.Resources.Requests.Cpu()
	if request == nil || request.String() != "6" {
		t.Fatalf("cpu request = %v, want 6", request)
	}
	limit := container.Resources.Limits.Cpu()
	if limit == nil || limit.String() != "6" {
		t.Fatalf("cpu limit = %v, want 6", limit)
	}
}

func TestNewAppRunnerK8sResources_UsesRecreateAndReadinessProbe(t *testing.T) {
	res := mustNewAppRunnerK8sResources(t, baseAppRunnerSpec())

	require.Equal(t, appsv1.RecreateDeploymentStrategyType, res.Deployment.Spec.Strategy.Type)
	container := res.Deployment.Spec.Template.Spec.Containers[0]
	require.NotNil(t, container.ReadinessProbe)
	require.NotNil(t, container.ReadinessProbe.HTTPGet)
	require.Equal(t, "/readyz", container.ReadinessProbe.HTTPGet.Path)
	require.Equal(t, intstr.FromString("http"), container.ReadinessProbe.HTTPGet.Port)
}

func TestNewAppRunnerK8sResources_FractionalCPU(t *testing.T) {
	cases := []struct {
		cpu  appdeploy.MilliCPU
		want string
	}{
		{1100, "1100m"},
		{2300, "2300m"},
		{500, "500m"},
		{2 * appdeploy.MilliCPUPerCore, "2"},
	}
	for _, tc := range cases {
		spec := baseAppRunnerSpec()
		spec.CPU = tc.cpu
		res := mustNewAppRunnerK8sResources(t, spec)
		container := res.Deployment.Spec.Template.Spec.Containers[0]
		if got := container.Resources.Requests.Cpu().String(); got != tc.want {
			t.Errorf("cpu=%v request = %q, want %q", tc.cpu, got, tc.want)
		}
		if got := container.Resources.Limits.Cpu().String(); got != tc.want {
			t.Errorf("cpu=%v limit = %q, want %q", tc.cpu, got, tc.want)
		}
	}
}

func TestNewAppRunnerK8sResources_MemorySizing(t *testing.T) {
	const mib = int64(1) << 20
	cases := []struct {
		name       string
		cpu        appdeploy.MilliCPU
		override   int
		maxMemMiB  *int64
		wantReqMiB int64
		wantLimMiB int64
	}{
		{name: "derived from cpu", cpu: 2 * appdeploy.MilliCPUPerCore, wantReqMiB: 640, wantLimMiB: 1024},
		{name: "scales with cpu", cpu: 4 * appdeploy.MilliCPUPerCore, wantReqMiB: 896, wantLimMiB: 1536},
		{name: "override pins the worker pool", cpu: 2 * appdeploy.MilliCPUPerCore, override: 48, wantReqMiB: 1152, wantLimMiB: 2048},
		{name: "chosen ceiling wins", cpu: 2 * appdeploy.MilliCPUPerCore, maxMemMiB: new(int64(2048)), wantReqMiB: 640, wantLimMiB: 2048},
		{name: "ceiling under the floor is lifted to it", cpu: 4 * appdeploy.MilliCPUPerCore, maxMemMiB: new(int64(512)), wantReqMiB: 896, wantLimMiB: 896},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := baseAppRunnerSpec()
			spec.CPU = tc.cpu
			spec.WorkerPoolSizeOverride = tc.override
			spec.MaxMemoryMiB = tc.maxMemMiB
			container := mustNewAppRunnerK8sResources(t, spec).Deployment.Spec.Template.Spec.Containers[0]

			if got := container.Resources.Requests.Memory().Value(); got != tc.wantReqMiB*mib {
				t.Errorf("memory request = %d MiB, want %d", got/mib, tc.wantReqMiB)
			}
			if got := container.Resources.Limits.Memory().Value(); got != tc.wantLimMiB*mib {
				t.Errorf("memory limit = %d MiB, want %d", got/mib, tc.wantLimMiB)
			}
		})
	}
}

func TestNewAppRunnerK8sResources_DoesNotRenderPreforkToggle(t *testing.T) {
	spec := baseAppRunnerSpec()
	res := mustNewAppRunnerK8sResources(t, spec)
	env := res.Deployment.Spec.Template.Spec.Containers[0].Env
	if e := findEnv(env, "APPRUNNER_PREFORK"); e != nil {
		t.Fatalf("APPRUNNER_PREFORK should not be rendered, got %v", e)
	}
}

func TestNewAppRunnerK8sResources_InjectsOTLPAuthEnv(t *testing.T) {
	spec := baseAppRunnerSpec()
	spec.Observability = &AppRunnerObservabilitySpec{
		Enabled:        true,
		OTLPEndpoint:   "http://enterprise-collector:4318",
		OTLPAuthHeader: "Bearer token",
	}

	res := mustNewAppRunnerK8sResources(t, spec)
	env := res.Deployment.Spec.Template.Spec.Containers[0].Env

	got := findEnv(env, "APP_RUNNER_OTLP_AUTH")
	if got == nil {
		t.Fatalf("APP_RUNNER_OTLP_AUTH env not injected; env=%v", env)
	}
	if got.ValueFrom == nil || got.ValueFrom.SecretKeyRef == nil {
		t.Fatalf("APP_RUNNER_OTLP_AUTH must be a SecretKeyRef env, got %+v", got)
	}
	if got.ValueFrom.SecretKeyRef.Name != spec.Name {
		t.Errorf("SecretKeyRef.Name = %q, want %q", got.ValueFrom.SecretKeyRef.Name, spec.Name)
	}
	if got.ValueFrom.SecretKeyRef.Key != appRunnerOTLPAuthKey {
		t.Errorf("SecretKeyRef.Key = %q, want %q", got.ValueFrom.SecretKeyRef.Key, appRunnerOTLPAuthKey)
	}
	if got.Value != "" {
		t.Errorf("SecretKeyRef env must not carry an inline value, got %q", got.Value)
	}
	if got := string(res.Secret.Data[appRunnerOTLPAuthKey]); got != "Bearer token" {
		t.Errorf("Secret[%s] = %q, want %q", appRunnerOTLPAuthKey, got, "Bearer token")
	}
	if cm := res.ConfigMap.Data[appRunnerConfigKey]; strings.Contains(cm, "Bearer token") {
		t.Errorf("ConfigMap must not contain raw auth credential:\n%s", cm)
	}
}

func TestNewAppRunnerK8sResources_InjectsInnerSecret(t *testing.T) {
	spec := baseAppRunnerSpec()
	spec.InnerSecret = "shared-inner-secret"

	res := mustNewAppRunnerK8sResources(t, spec)
	env := res.Deployment.Spec.Template.Spec.Containers[0].Env

	got := findEnv(env, appRunnerInnerSecretEnvName)
	if got == nil {
		t.Fatalf("%s env not injected; env=%v", appRunnerInnerSecretEnvName, env)
	}
	if got.ValueFrom == nil || got.ValueFrom.SecretKeyRef == nil {
		t.Fatalf("%s must be a SecretKeyRef env, got %+v", appRunnerInnerSecretEnvName, got)
	}
	if got.ValueFrom.SecretKeyRef.Name != spec.Name {
		t.Errorf("SecretKeyRef.Name = %q, want %q", got.ValueFrom.SecretKeyRef.Name, spec.Name)
	}
	if got.ValueFrom.SecretKeyRef.Key != appRunnerInnerSecretKey {
		t.Errorf("SecretKeyRef.Key = %q, want %q", got.ValueFrom.SecretKeyRef.Key, appRunnerInnerSecretKey)
	}
	if got.Value != "" {
		t.Errorf("SecretKeyRef env must not carry an inline value, got %q", got.Value)
	}
	if got := string(res.Secret.Data[appRunnerInnerSecretKey]); got != "shared-inner-secret" {
		t.Errorf("Secret[%s] = %q, want %q", appRunnerInnerSecretKey, got, "shared-inner-secret")
	}
	cm := res.ConfigMap.Data[appRunnerConfigKey]
	if strings.Contains(cm, "shared-inner-secret") {
		t.Errorf("ConfigMap must not contain raw inner secret:\n%s", cm)
	}
	if !strings.Contains(cm, "${"+appRunnerInnerSecretEnvName+":}") {
		t.Errorf("ConfigMap must reference inner secret via env placeholder:\n%s", cm)
	}
}

func TestNewAppRunnerK8sResources_OmitsInnerSecretWhenUnset(t *testing.T) {
	spec := baseAppRunnerSpec()

	res := mustNewAppRunnerK8sResources(t, spec)
	if got := findEnv(res.Deployment.Spec.Template.Spec.Containers[0].Env, appRunnerInnerSecretEnvName); got != nil {
		t.Errorf("%s env must be omitted when inner secret is unset, got %+v", appRunnerInnerSecretEnvName, got)
	}
	if _, ok := res.Secret.Data[appRunnerInnerSecretKey]; ok {
		t.Errorf("Secret[%s] must be omitted when inner secret is unset", appRunnerInnerSecretKey)
	}
}

func TestNewAppRunnerK8sResources_InjectsCodeExecutionEnv(t *testing.T) {
	spec := baseAppRunnerSpec()

	res := mustNewAppRunnerK8sResources(t, spec)
	env := res.Deployment.Spec.Template.Spec.Containers[0].Env

	endpoint := findEnv(env, appRunnerCodeEndpointEnvName)
	if endpoint == nil {
		t.Fatalf("%s env not injected; env=%v", appRunnerCodeEndpointEnvName, env)
	}
	if endpoint.Value != spec.CodeExecution.Endpoint {
		t.Errorf("%s = %q, want %q", appRunnerCodeEndpointEnvName, endpoint.Value, spec.CodeExecution.Endpoint)
	}

	apiKey := findEnv(env, appRunnerCodeAPIKeyEnvName)
	if apiKey == nil {
		t.Fatalf("%s env not injected; env=%v", appRunnerCodeAPIKeyEnvName, env)
	}
	if apiKey.ValueFrom == nil || apiKey.ValueFrom.SecretKeyRef == nil {
		t.Fatalf("%s must be a SecretKeyRef env, got %+v", appRunnerCodeAPIKeyEnvName, apiKey)
	}
	if apiKey.ValueFrom.SecretKeyRef.Name != spec.Name {
		t.Errorf("SecretKeyRef.Name = %q, want %q", apiKey.ValueFrom.SecretKeyRef.Name, spec.Name)
	}
	if apiKey.ValueFrom.SecretKeyRef.Key != appRunnerCodeAPIKeyKey {
		t.Errorf("SecretKeyRef.Key = %q, want %q", apiKey.ValueFrom.SecretKeyRef.Key, appRunnerCodeAPIKeyKey)
	}
	if apiKey.Value != "" {
		t.Errorf("%s must not carry an inline value, got %q", appRunnerCodeAPIKeyEnvName, apiKey.Value)
	}
	if got := string(res.Secret.Data[appRunnerCodeAPIKeyKey]); got != spec.CodeExecution.APIKey {
		t.Errorf("Secret[%s] = %q, want %q", appRunnerCodeAPIKeyKey, got, spec.CodeExecution.APIKey)
	}
	if cm := res.ConfigMap.Data[appRunnerConfigKey]; strings.Contains(cm, spec.CodeExecution.APIKey) {
		t.Errorf("ConfigMap must not contain raw code execution api key:\n%s", cm)
	}
}

func TestNewAppRunnerK8sResources_RejectsMissingCodeExecutionConfig(t *testing.T) {
	spec := baseAppRunnerSpec()
	spec.CodeExecution = nil

	if _, err := newAppRunnerK8sResources(spec); err == nil {
		t.Fatal("newAppRunnerK8sResources() error = nil, want missing code execution config")
	}
}

func TestNewAppRunnerK8sResources_RejectsMissingPluginDaemonConfig(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*AppRunnerApplySpec)
	}{
		{
			name: "endpoint",
			mutate: func(spec *AppRunnerApplySpec) {
				spec.PluginDaemonEndpoint = ""
			},
		},
		{
			name: "key",
			mutate: func(spec *AppRunnerApplySpec) {
				spec.PluginDaemonKey = ""
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := baseAppRunnerSpec()
			tt.mutate(&spec)

			if _, err := newAppRunnerK8sResources(spec); err == nil {
				t.Fatal("newAppRunnerK8sResources() error = nil")
			}
		})
	}
}

func TestNewAppRunnerK8sResources_PodTemplateChecksumTracksContent(t *testing.T) {
	podAnnotations := func(spec AppRunnerApplySpec) map[string]string {
		return mustNewAppRunnerK8sResources(t, spec).Deployment.Spec.Template.ObjectMeta.Annotations
	}

	base := podAnnotations(baseAppRunnerSpec())
	if base[appRunnerConfigChecksumKey] == "" || base[appRunnerSecretChecksumKey] == "" {
		t.Fatalf("pod template must carry config and secret checksums, got %v", base)
	}

	stable := podAnnotations(baseAppRunnerSpec())
	if stable[appRunnerConfigChecksumKey] != base[appRunnerConfigChecksumKey] ||
		stable[appRunnerSecretChecksumKey] != base[appRunnerSecretChecksumKey] {
		t.Fatalf("checksums must be stable for identical input: %v vs %v", base, stable)
	}

	cfgChanged := baseAppRunnerSpec()
	cfgChanged.Observability = &AppRunnerObservabilitySpec{
		Enabled:      true,
		OTLPEndpoint: "http://collector:4318",
	}
	if got := podAnnotations(cfgChanged); got[appRunnerConfigChecksumKey] == base[appRunnerConfigChecksumKey] {
		t.Errorf("config checksum must change when rendered config changes")
	}

	secretChanged := baseAppRunnerSpec()
	secretChanged.JoinToken = "rotated-join-token"
	if got := podAnnotations(secretChanged); got[appRunnerSecretChecksumKey] == base[appRunnerSecretChecksumKey] {
		t.Errorf("secret checksum must change when join token rotates")
	}

	codeKeyChanged := baseAppRunnerSpec()
	codeKeyChanged.CodeExecution = &AppRunnerCodeExecutionSpec{
		Endpoint: "http://dify-sandbox-svc:8194",
		APIKey:   "rotated-sandbox-key",
	}
	if got := podAnnotations(codeKeyChanged); got[appRunnerSecretChecksumKey] == base[appRunnerSecretChecksumKey] {
		t.Errorf("secret checksum must change when code execution api key rotates")
	}
}

func TestNewAppRunnerK8sResources_NoOTLPAuthEnvWhenUnset(t *testing.T) {
	cases := map[string]*AppRunnerObservabilitySpec{
		"nil observability": nil,
		"enabled without auth ref": {
			Enabled:      true,
			OTLPEndpoint: "http://enterprise-collector:4318",
		},
		"auth ref but disabled": {
			Enabled:        false,
			OTLPAuthHeader: "Bearer token",
		},
	}

	for name, obs := range cases {
		t.Run(name, func(t *testing.T) {
			spec := baseAppRunnerSpec()
			spec.Observability = obs

			res := mustNewAppRunnerK8sResources(t, spec)
			env := res.Deployment.Spec.Template.Spec.Containers[0].Env

			if got := findEnv(env, "APP_RUNNER_OTLP_AUTH"); got != nil {
				t.Fatalf("APP_RUNNER_OTLP_AUTH env must not be injected; got %+v", got)
			}
			if _, ok := res.Secret.Data[appRunnerOTLPAuthKey]; ok {
				t.Fatalf("Secret must not contain %s when auth is unset", appRunnerOTLPAuthKey)
			}
			if got := findEnv(env, "APP_RUNNER_CONTROL_JOIN_TOKEN"); got == nil {
				t.Fatalf("APP_RUNNER_CONTROL_JOIN_TOKEN env missing; env=%v", env)
			}
		})
	}
}

func TestNewAppRunnerK8sResources_IncludeContentRenderedWhenSet(t *testing.T) {
	spec := baseAppRunnerSpec()
	spec.Observability = &AppRunnerObservabilitySpec{
		Enabled:        true,
		OTLPEndpoint:   "http://enterprise-collector:4318",
		IncludeContent: true,
	}

	res := mustNewAppRunnerK8sResources(t, spec)
	cm := res.ConfigMap.Data[appRunnerConfigKey]
	if !strings.Contains(cm, "include_content: true") {
		t.Fatalf("ConfigMap missing include_content: true (the content gate must flow into the rendered yaml):\n%s", cm)
	}
}

func TestNewAppRunnerK8sResources_IncludeContentOmittedWhenUnset(t *testing.T) {
	spec := baseAppRunnerSpec()
	spec.Observability = &AppRunnerObservabilitySpec{
		Enabled:      true,
		OTLPEndpoint: "http://enterprise-collector:4318",
	}

	res := mustNewAppRunnerK8sResources(t, spec)
	cm := res.ConfigMap.Data[appRunnerConfigKey]
	if strings.Contains(cm, "include_content") {
		t.Fatalf("ConfigMap must omit include_content when off:\n%s", cm)
	}
}

func TestNewAppRunnerK8sResources_InjectsSlimRemoteConnection(t *testing.T) {
	spec := baseAppRunnerSpec()
	res := mustNewAppRunnerK8sResources(t, spec)
	env := res.Deployment.Spec.Template.Spec.Containers[0].Env

	if mode := findEnv(env, "APPRUNNER_SLIM_MODE"); mode != nil {
		t.Fatalf("APPRUNNER_SLIM_MODE must come from app-runner config; got %+v", mode)
	}

	addr := findEnv(env, "APPRUNNER_SLIM_DAEMON_ADDR")
	if addr == nil {
		t.Fatalf("APPRUNNER_SLIM_DAEMON_ADDR not injected; env=%v", env)
	}
	if addr.Value != spec.PluginDaemonEndpoint {
		t.Errorf("APPRUNNER_SLIM_DAEMON_ADDR = %q, want %q", addr.Value, spec.PluginDaemonEndpoint)
	}

	key := findEnv(env, "APPRUNNER_SLIM_DAEMON_KEY")
	if key == nil {
		t.Fatalf("APPRUNNER_SLIM_DAEMON_KEY not injected; env=%v", env)
	}
	if key.ValueFrom == nil || key.ValueFrom.SecretKeyRef == nil {
		t.Fatalf("APPRUNNER_SLIM_DAEMON_KEY must be a SecretKeyRef env, got %+v", key)
	}
	if key.ValueFrom.SecretKeyRef.Name != spec.Name {
		t.Errorf("SecretKeyRef.Name = %q, want %q", key.ValueFrom.SecretKeyRef.Name, spec.Name)
	}
	if key.ValueFrom.SecretKeyRef.Key != appRunnerPluginDaemonKey {
		t.Errorf("SecretKeyRef.Key = %q, want %q", key.ValueFrom.SecretKeyRef.Key, appRunnerPluginDaemonKey)
	}
	if key.Value != "" {
		t.Errorf("APPRUNNER_SLIM_DAEMON_KEY must not carry an inline value, got %q", key.Value)
	}
	if got := string(res.Secret.Data[appRunnerPluginDaemonKey]); got != spec.PluginDaemonKey {
		t.Errorf("Secret plugin daemon key = %q, want %q", got, spec.PluginDaemonKey)
	}
}

func TestNewAppRunnerK8sResources_CarriesMultimodalSendFormat(t *testing.T) {
	spec := baseAppRunnerSpec()
	env := mustNewAppRunnerK8sResources(t, spec).Deployment.Spec.Template.Spec.Containers[0].Env
	if format := findEnv(env, multimodalSendFormatEnvName); format != nil {
		t.Fatalf("%s must be omitted when enterprise has none; got %+v", multimodalSendFormatEnvName, format)
	}

	spec.MultimodalSendFormat = "url"
	env = mustNewAppRunnerK8sResources(t, spec).Deployment.Spec.Template.Spec.Containers[0].Env
	format := findEnv(env, multimodalSendFormatEnvName)
	if format == nil {
		t.Fatalf("%s not injected; env=%v", multimodalSendFormatEnvName, env)
	}
	if format.Value != "url" {
		t.Errorf("%s = %q, want %q", multimodalSendFormatEnvName, format.Value, "url")
	}
}
