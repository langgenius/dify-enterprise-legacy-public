package k8s

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

const testReconcileIntervalSec = 10

type fakeProbeClient struct {
	namespaceCalls     int
	namespaceExists    bool
	namespaceErr       error
	applyErr           error
	applyErrByName     map[string]error
	applySpec          AppRunnerApplySpec
	appliedSpecs       []AppRunnerApplySpec
	listNames          []string
	listErr            error
	listSpec           AppRunnerListSpec
	deletedNames       []string
	deleteErrByName    map[string]error
	joinToken          string
	joinTokenErr       error
	joinTokenErrByName map[string]error
	joinTokenSets      []AppRunnerJoinTokenSpec
	joinTokenSetErr    error
}

func (f *fakeProbeClient) NamespaceExists(context.Context, string) (bool, error) {
	f.namespaceCalls++
	return f.namespaceExists, f.namespaceErr
}

func (f *fakeProbeClient) ApplyAppRunner(_ context.Context, spec AppRunnerApplySpec) error {
	f.applySpec = spec
	f.appliedSpecs = append(f.appliedSpecs, spec)
	if err := f.applyErrByName[spec.Name]; err != nil {
		return err
	}
	return f.applyErr
}

func (f *fakeProbeClient) GetAppRunnerJoinToken(_ context.Context, _ string, name string) (string, error) {
	if err := f.joinTokenErrByName[name]; err != nil {
		return "", err
	}
	return f.joinToken, f.joinTokenErr
}

func (f *fakeProbeClient) SetAppRunnerJoinToken(_ context.Context, spec AppRunnerJoinTokenSpec) error {
	f.joinTokenSets = append(f.joinTokenSets, spec)
	if f.joinTokenSetErr == nil {
		f.joinToken = spec.JoinToken
	}
	return f.joinTokenSetErr
}

func (f *fakeProbeClient) DeleteAppRunner(_ context.Context, spec AppRunnerDeleteSpec) error {
	f.deletedNames = append(f.deletedNames, spec.Name)
	return f.deleteErrByName[spec.Name]
}

func (f *fakeProbeClient) ListAppRunnerNames(_ context.Context, spec AppRunnerListSpec) ([]string, error) {
	f.listSpec = spec
	return f.listNames, f.listErr
}

func newTestProvisioner(client *fakeProbeClient) *BackendProvisioner {
	return newBackendProvisionerForTest(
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
}

func newBackendProvisionerForTest(
	newClient ProbeClientFactory,
	runtime AppRunnerRuntimeConfig,
	isolated biz.DeploymentRepo,
	joinTokens RunnerJoinTokens,
) *BackendProvisioner {
	if runtime.ReconcileIntervalSec == 0 {
		runtime.ReconcileIntervalSec = testReconcileIntervalSec
	}
	return NewBackendProvisioner(BackendProvisionerParams{
		NewClient:  newClient,
		Runtime:    runtime,
		Isolated:   isolated,
		JoinTokens: joinTokens,
	})
}

func bootstrapEnvironment(ctx context.Context, provisioner *BackendProvisioner, spec biz.EnvironmentSpec) error {
	if err := provisioner.CheckEnvironmentAccess(ctx, spec); err != nil {
		return err
	}
	return provisioner.ReconcileEnvironment(ctx, spec)
}

type fakeRunnerJoinTokens struct {
	joinTokens  map[uuid.UUID]string
	pending     map[uuid.UUID]string
	issues      int
	beforeStore func()
	verifyErr   error
}

func newFakeRunnerJoinTokens() *fakeRunnerJoinTokens {
	return &fakeRunnerJoinTokens{
		joinTokens: make(map[uuid.UUID]string),
		pending:    make(map[uuid.UUID]string),
	}
}

func (m *fakeRunnerJoinTokens) VerifyJoinToken(_ context.Context, runnerID uuid.UUID, token string) error {
	if m.verifyErr != nil {
		return m.verifyErr
	}
	if m.joinTokens[runnerID] != token {
		return biz.ErrInvalidRunnerJoinToken
	}
	return nil
}

func (m *fakeRunnerJoinTokens) GenerateJoinToken(runnerID uuid.UUID) (biz.RunnerJoinToken, error) {
	issued, err := biz.NewRunnerJoinToken(runnerID)
	if err == nil {
		m.pending[runnerID] = issued.Token
	}
	return issued, err
}

func (m *fakeRunnerJoinTokens) StoreJoinTokenDigest(_ context.Context, runnerID uuid.UUID, digest string) error {
	if m.beforeStore != nil {
		m.beforeStore()
	}
	token := m.pending[runnerID]
	if token == "" || !biz.VerifyRunnerJoinToken(token, digest) {
		return biz.ErrInvalidRunnerJoinToken
	}
	m.joinTokens[runnerID] = token
	delete(m.pending, runnerID)
	m.issues++
	return nil
}

func TestBuildAppRunnerApplySpecReusesValidJoinToken(t *testing.T) {
	client := &fakeProbeClient{}
	joinTokens := newFakeRunnerJoinTokens()
	spec := testSpec()
	issued, err := biz.NewRunnerJoinToken(spec.RunnerID)
	joinToken := issued.Token
	if err != nil {
		t.Fatalf("NewRunnerJoinToken: %v", err)
	}
	client.joinToken = joinToken
	joinTokens.joinTokens[spec.RunnerID] = joinToken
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
		joinTokens,
	)

	applySpec, err := exec.buildAppRunnerApplySpec(t.Context(), client, spec)
	if err != nil {
		t.Fatalf("buildAppRunnerApplySpec: %v", err)
	}
	if applySpec.JoinToken != joinToken {
		t.Fatalf("join token changed during reconcile")
	}
	if joinTokens.issues != 0 || len(client.joinTokenSets) != 0 {
		t.Fatalf("valid join token was rotated")
	}
}

func TestBuildAppRunnerApplySpecStoresSecretBeforeDigest(t *testing.T) {
	client := &fakeProbeClient{joinToken: "invalid"}
	joinTokens := newFakeRunnerJoinTokens()
	joinTokens.beforeStore = func() {
		if len(client.joinTokenSets) != 1 {
			t.Fatalf("join token digest stored before Kubernetes Secret")
		}
	}
	spec := testSpec()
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
		joinTokens,
	)

	applySpec, err := exec.buildAppRunnerApplySpec(t.Context(), client, spec)
	if err != nil {
		t.Fatalf("buildAppRunnerApplySpec: %v", err)
	}
	if len(client.joinTokenSets) != 1 || joinTokens.issues != 1 {
		t.Fatalf("join token rotation did not update both Secret and digest")
	}
	if applySpec.JoinToken != client.joinToken {
		t.Fatalf("apply spec join token differs from persisted Secret")
	}
}

func TestBuildAppRunnerApplySpecPropagatesJoinTokenLookupFailure(t *testing.T) {
	client := &fakeProbeClient{joinToken: "persisted-token"}
	lookupErr := errors.New("runner repository unavailable")
	joinTokens := newFakeRunnerJoinTokens()
	joinTokens.verifyErr = lookupErr
	spec := testSpec()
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
		joinTokens,
	)

	_, err := exec.buildAppRunnerApplySpec(t.Context(), client, spec)
	if !errors.Is(err, lookupErr) {
		t.Fatalf("buildAppRunnerApplySpec error = %v, want %v", err, lookupErr)
	}
	if len(client.joinTokenSets) != 0 || joinTokens.issues != 0 {
		t.Fatal("join token was rotated after lookup failure")
	}
}

func testCodeExecutionConfig() *AppRunnerCodeExecutionConfig {
	return &AppRunnerCodeExecutionConfig{
		Endpoint: "http://dify-sandbox-svc:8194",
		APIKey:   "sandbox-key",
	}
}

func testSpec() biz.EnvironmentSpec {
	return biz.EnvironmentSpec{
		EnvironmentID: uuid.New(),
		RunnerID:      uuid.New(),
		Name:          "prod",
		Mode:          appdeploy.EnvironmentModeShared,
		Namespace:     "ns",
		CPU:           6 * appdeploy.MilliCPUPerCore,
	}
}

func TestBootstrap_HappyPath(t *testing.T) {
	client := &fakeProbeClient{}
	if err := bootstrapEnvironment(context.Background(), newTestProvisioner(client), testSpec()); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if client.applySpec.CPU != 6*appdeploy.MilliCPUPerCore {
		t.Fatalf("apply CPU = %v, want 6", client.applySpec.CPU)
	}
}

func TestReconcileIsolatedEnvironmentDoesNotReconcileRunners(t *testing.T) {
	client := &fakeProbeClient{}
	spec := testSpec()
	spec.Mode = appdeploy.EnvironmentModeIsolated

	if err := newTestProvisioner(client).ReconcileEnvironment(t.Context(), spec); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(client.appliedSpecs) != 0 {
		t.Fatalf("runner applies = %d, want 0", len(client.appliedSpecs))
	}
}

func TestReconcileSkipsEnvironmentValidation(t *testing.T) {
	client := &fakeProbeClient{
		namespaceErr: errors.New("unexpected validation"),
	}

	if err := newTestProvisioner(client).ReconcileEnvironment(t.Context(), testSpec()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if client.namespaceCalls != 0 {
		t.Fatalf("namespace calls = %d, want zero", client.namespaceCalls)
	}
}

func TestTeardown_DeletesAllOwnedAppRunners(t *testing.T) {
	spec := testSpec()
	client := &fakeProbeClient{
		listNames: []string{
			"app-runner-shared",
			"app-runner-isolated-one",
			"app-runner-isolated-two",
		},
	}

	if err := newTestProvisioner(client).TeardownEnvironment(context.Background(), spec); err != nil {
		t.Fatalf("teardown: %v", err)
	}
	if client.listSpec.Namespace != spec.Namespace || client.listSpec.EnvironmentID != spec.EnvironmentID {
		t.Fatalf("list spec = %+v, want namespace %q and environment %s", client.listSpec, spec.Namespace, spec.EnvironmentID)
	}
	if len(client.deletedNames) != len(client.listNames) {
		t.Fatalf("deleted %v, want %v", client.deletedNames, client.listNames)
	}
	for i, name := range client.listNames {
		if client.deletedNames[i] != name {
			t.Fatalf("deleted[%d] = %q, want %q", i, client.deletedNames[i], name)
		}
	}
}

func TestTeardown_ZeroOwnedAppRunnersSucceeds(t *testing.T) {
	client := &fakeProbeClient{}

	if err := newTestProvisioner(client).TeardownEnvironment(context.Background(), testSpec()); err != nil {
		t.Fatalf("teardown: %v", err)
	}
	if len(client.deletedNames) != 0 {
		t.Fatalf("deleted %v, want no resources", client.deletedNames)
	}
}

func TestBackendProvisionerTestConnectionUsesNamespacedAccess(t *testing.T) {
	t.Run("reachable", func(t *testing.T) {
		client := &fakeProbeClient{}
		spec := testSpec()
		result, err := newTestProvisioner(client).TestConnection(t.Context(), spec)

		if err != nil {
			t.Fatalf("TestConnection: %v", err)
		}
		if !result.OK {
			t.Fatalf("result = %+v, want reachable", result)
		}
		if client.listSpec.Namespace != spec.Namespace || client.listSpec.EnvironmentID != spec.EnvironmentID {
			t.Fatalf("list spec = %+v, want environment namespace and id", client.listSpec)
		}
		if client.namespaceCalls != 0 {
			t.Fatalf("namespace calls = %d, want zero", client.namespaceCalls)
		}
	})

	t.Run("forbidden", func(t *testing.T) {
		client := &fakeProbeClient{listErr: biz.ErrK8sForbidden}
		result, err := newTestProvisioner(client).TestConnection(t.Context(), testSpec())

		if err != nil {
			t.Fatalf("TestConnection: %v", err)
		}
		if result.OK {
			t.Fatalf("result = %+v, want unreachable", result)
		}
		if client.namespaceCalls != 0 {
			t.Fatalf("namespace calls = %d, want zero", client.namespaceCalls)
		}
	})

	t.Run("invalid client config", func(t *testing.T) {
		provisioner := newBackendProvisionerForTest(
			func(biz.EnvironmentSpec) (ProbeClient, error) {
				return nil, errors.New("invalid kubeconfig")
			},
			AppRunnerRuntimeConfig{},
			nil,
			nil,
		)
		result, err := provisioner.TestConnection(t.Context(), testSpec())

		if err != nil {
			t.Fatalf("TestConnection: %v", err)
		}
		if result.OK {
			t.Fatalf("result = %+v, want unreachable", result)
		}
	})
}

func TestBuildAppRunnerApplySpec_PreservesImagePullSecrets(t *testing.T) {
	client := &fakeProbeClient{}
	exec := newBackendProvisionerForTest(
		func(biz.EnvironmentSpec) (ProbeClient, error) { return client, nil },
		AppRunnerRuntimeConfig{
			ControlEndpoint:      "grpc.example:443",
			Image:                "img",
			PluginManagerBaseURL: "http://plugin-manager:8084",
			PluginDaemonEndpoint: "http://dify-plugin-daemon-svc.dify.svc:5002",
			PluginDaemonKey:      "plugin-daemon-key",
			ImagePullSecrets:     []string{"image-repo-secret", "image-repo-secret-docker"},
			CodeExecution:        testCodeExecutionConfig(),
		},
		nil,
		newFakeRunnerJoinTokens(),
	)

	spec, err := exec.buildAppRunnerApplySpec(context.Background(), client, testSpec())
	if err != nil {
		t.Fatalf("buildAppRunnerApplySpec: %v", err)
	}
	if len(spec.ImagePullSecrets) != 2 {
		t.Fatalf("len(ImagePullSecrets) = %d, want 2: %+v", len(spec.ImagePullSecrets), spec.ImagePullSecrets)
	}
	if spec.ImagePullSecrets[0] != "image-repo-secret" {
		t.Errorf("ImagePullSecrets[0] = %q, want image-repo-secret", spec.ImagePullSecrets[0])
	}
	if spec.ImagePullSecrets[1] != "image-repo-secret-docker" {
		t.Errorf("ImagePullSecrets[1] = %q, want image-repo-secret-docker", spec.ImagePullSecrets[1])
	}
}

func TestBuildAppRunnerApplySpec_AddsEnvironmentMetadata(t *testing.T) {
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
	in := testSpec()
	in.Name = "生产环境"
	in.Mode = appdeploy.EnvironmentModeIsolated

	spec, err := exec.buildAppRunnerApplySpec(context.Background(), client, in)
	if err != nil {
		t.Fatalf("buildAppRunnerApplySpec: %v", err)
	}
	if got := spec.Labels[appRunnerLabelEnvironmentID]; got != in.EnvironmentID.String() {
		t.Fatalf("environment_id label = %q, want %q", got, in.EnvironmentID.String())
	}
	if got := spec.Labels[appRunnerLabelEnvironmentMode]; got != string(appdeploy.EnvironmentModeIsolated) {
		t.Fatalf("environment-mode label = %q, want isolated", got)
	}
	if _, ok := spec.Labels["appdeploy.dify.ai/environment-name"]; ok {
		t.Fatal("environment name must not be a label")
	}
	if got := spec.Annotations[appRunnerAnnotationEnvironmentName]; got != "生产环境" {
		t.Fatalf("environment-name annotation = %q, want original name", got)
	}
}

func TestBuildAppRunnerApplySpec_RejectsMissingEnvironmentMetadata(t *testing.T) {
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
	in := testSpec()
	in.Name = " "

	_, err := exec.buildAppRunnerApplySpec(context.Background(), client, in)
	if err == nil {
		t.Fatal("buildAppRunnerApplySpec err = nil, want error")
	}
}

func TestBootstrap_InvalidEnvironmentMetadataIsTerminal(t *testing.T) {
	exec := newBackendProvisionerForTest(
		func(biz.EnvironmentSpec) (ProbeClient, error) {
			return &fakeProbeClient{}, nil
		},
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
	in := testSpec()
	in.Mode = ""

	err := exec.ReconcileEnvironment(context.Background(), in)
	be, ok := biz.AsBootstrapError(err)
	if !ok || be.Code != biz.BootstrapErrInvalidK8sConfig || !be.Code.IsTerminal() {
		t.Fatalf("want terminal invalid_k8s_config, got %v", err)
	}
}

func TestBootstrap_AuthRejectedIsTerminal(t *testing.T) {
	client := &fakeProbeClient{listErr: biz.ErrK8sUnauthorized}
	err := newTestProvisioner(client).CheckEnvironmentAccess(context.Background(), testSpec())
	be, ok := biz.AsBootstrapError(err)
	if !ok || be.Code != biz.BootstrapErrAuthRejected || !be.Code.IsTerminal() {
		t.Fatalf("want terminal auth_rejected, got %v", err)
	}
}

func TestBootstrap_UnreachableIsTransient(t *testing.T) {
	client := &fakeProbeClient{listErr: errors.New("dial tcp: timeout")}
	err := newTestProvisioner(client).CheckEnvironmentAccess(context.Background(), testSpec())
	be, ok := biz.AsBootstrapError(err)
	if !ok || be.Code != biz.BootstrapErrK8sUnreachable || be.Code.IsTerminal() {
		t.Fatalf("want transient k8s_unreachable, got %v", err)
	}
}

func TestBootstrap_InvalidK8sConfigIsTerminal(t *testing.T) {
	exec := newBackendProvisionerForTest(
		func(biz.EnvironmentSpec) (ProbeClient, error) {
			return nil, errors.New("invalid configuration: no Host set")
		},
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
	err := exec.CheckEnvironmentAccess(context.Background(), testSpec())
	be, ok := biz.AsBootstrapError(err)
	if !ok || be.Code != biz.BootstrapErrInvalidK8sConfig || !be.Code.IsTerminal() {
		t.Fatalf("want terminal invalid_k8s_config, got %v", err)
	}
}

func TestBootstrap_ControlEndpointInvalidIsTerminal(t *testing.T) {
	exec := newBackendProvisionerForTest(
		func(biz.EnvironmentSpec) (ProbeClient, error) {
			return &fakeProbeClient{}, nil
		},
		AppRunnerRuntimeConfig{
			ControlEndpoint:      ":9000",
			Image:                "img",
			PluginManagerBaseURL: "http://plugin-manager:8084",
			PluginDaemonEndpoint: "http://dify-plugin-daemon-svc.dify.svc:5002",
			PluginDaemonKey:      "plugin-daemon-key",
			CodeExecution:        testCodeExecutionConfig(),
		},
		nil,
		newFakeRunnerJoinTokens(),
	)
	err := exec.ReconcileEnvironment(context.Background(), testSpec())
	be, ok := biz.AsBootstrapError(err)
	if !ok || be.Code != biz.BootstrapErrControlEndpointInvalid || !be.Code.IsTerminal() {
		t.Fatalf("want terminal control_endpoint_invalid, got %v", err)
	}
}

func TestBootstrap_CodeExecutionConfigMissingIsTerminal(t *testing.T) {
	exec := newBackendProvisionerForTest(
		func(biz.EnvironmentSpec) (ProbeClient, error) {
			return &fakeProbeClient{}, nil
		},
		AppRunnerRuntimeConfig{
			ControlEndpoint:      "grpc.example:443",
			Image:                "img",
			PluginManagerBaseURL: "http://plugin-manager:8084",
			PluginDaemonEndpoint: "http://dify-plugin-daemon-svc.dify.svc:5002",
			PluginDaemonKey:      "plugin-daemon-key",
		},
		nil,
		newFakeRunnerJoinTokens(),
	)
	err := exec.ReconcileEnvironment(context.Background(), testSpec())
	be, ok := biz.AsBootstrapError(err)
	if !ok || be.Code != biz.BootstrapErrInvalidK8sConfig || !be.Code.IsTerminal() {
		t.Fatalf("want terminal invalid_k8s_config, got %v", err)
	}
}

func TestBootstrap_NamespaceMissingIsTerminal(t *testing.T) {
	client := &fakeProbeClient{}
	provisioner := newTestProvisioner(client)
	provisioner.placement.ArbitraryNamespaceEnabled = true
	err := provisioner.CheckEnvironmentAccess(context.Background(), testSpec())
	be, ok := biz.AsBootstrapError(err)
	if !ok || be.Code != biz.BootstrapErrNamespaceMissing || !be.Code.IsTerminal() {
		t.Fatalf("want terminal namespace_missing, got %v", err)
	}
}

func TestBootstrap_InsufficientRBACIsTerminal(t *testing.T) {
	client := &fakeProbeClient{
		namespaceExists: true,
		listErr:         biz.ErrK8sForbidden,
	}
	provisioner := newTestProvisioner(client)
	provisioner.placement.ArbitraryNamespaceEnabled = true
	err := provisioner.CheckEnvironmentAccess(context.Background(), testSpec())
	be, ok := biz.AsBootstrapError(err)
	if !ok || be.Code != biz.BootstrapErrInsufficientRBAC || !be.Code.IsTerminal() {
		t.Fatalf("want terminal insufficient_rbac, got %v", err)
	}
}

func TestCheckEnvironmentAccess_DefaultNamespaceModeSkipsNamespaceLookup(t *testing.T) {
	client := &fakeProbeClient{namespaceErr: errors.New("namespace lookup must not run")}
	provisioner := NewBackendProvisioner(BackendProvisionerParams{
		NewClient: func(biz.EnvironmentSpec) (ProbeClient, error) { return client, nil },
		Placement: biz.EnvironmentPlacement{Namespace: "ns"},
	})

	if err := provisioner.CheckEnvironmentAccess(t.Context(), testSpec()); err != nil {
		t.Fatalf("CheckEnvironmentAccess: %v", err)
	}
	if client.namespaceCalls != 0 {
		t.Fatalf("namespace calls = %d, want zero", client.namespaceCalls)
	}
}

// Applying the spec is the whole job: a runner proves itself by dialling in and
// applying an assignment, never by being probed from here. ProbeClient has no
// readiness call at all, so reconcile cannot wait on a pod even by accident.
func TestReconcileEnvironmentSucceedsWithoutWaitingForPods(t *testing.T) {
	client := &fakeProbeClient{}
	if err := newTestProvisioner(client).ReconcileEnvironment(context.Background(), testSpec()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(client.appliedSpecs) != 1 {
		t.Fatalf("applied specs = %d, want 1", len(client.appliedSpecs))
	}
}
