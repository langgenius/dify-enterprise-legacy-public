//go:build envtest

package k8s

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

var envtestClient kubernetes.Interface

func TestMain(m *testing.M) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		os.Exit(m.Run())
	}
	environment := &envtest.Environment{}
	cfg, err := environment.Start()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "start envtest: %v\n", err)
		os.Exit(1)
	}
	envtestClient, err = kubernetes.NewForConfig(cfg)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "create envtest client: %v\n", err)
		_ = environment.Stop()
		os.Exit(1)
	}
	code := m.Run()
	if err := environment.Stop(); err != nil && code == 0 {
		_, _ = fmt.Fprintf(os.Stderr, "stop envtest: %v\n", err)
		code = 1
	}
	os.Exit(code)
}

func startEnvtest(t *testing.T) kubernetes.Interface {
	t.Helper()
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Skip("KUBEBUILDER_ASSETS unset; run `setup-envtest use` first")
	}
	return envtestClient
}

func createNamespace(t *testing.T, cs kubernetes.Interface, name string) {
	t.Helper()
	ctx := context.Background()
	_, err := cs.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: name},
	}, metav1.CreateOptions{})
	if err != nil {
		t.Fatalf("create namespace %s: %v", name, err)
	}
}

func TestEnvtestNamespacedConnectivity(t *testing.T) {
	cs := startEnvtest(t)
	client := &realProbeClient{cs: cs}
	const namespace = "appdeploy-connectivity"
	createNamespace(t, cs, namespace)

	_, err := client.ListAppRunnerNames(context.Background(), AppRunnerListSpec{
		Namespace:     namespace,
		EnvironmentID: uuid.New(),
	})
	if err != nil {
		t.Fatalf("ListAppRunnerNames: %v", err)
	}
}

func TestEnvtestNamespaceExists(t *testing.T) {
	cs := startEnvtest(t)
	client := &realProbeClient{cs: cs}
	ctx := context.Background()

	const ns = "appdeploy-rbac"
	createNamespace(t, cs, ns)

	exists, err := client.NamespaceExists(ctx, ns)
	if err != nil {
		t.Fatalf("NamespaceExists(%s): %v", ns, err)
	}
	if !exists {
		t.Fatalf("namespace %s should exist", ns)
	}

	missing, err := client.NamespaceExists(ctx, "appdeploy-absent")
	if err != nil {
		t.Fatalf("NamespaceExists(absent): %v", err)
	}
	if missing {
		t.Fatal("a never-created namespace must not report as existing")
	}
}

func TestEnvtestApplyAppRunner(t *testing.T) {
	cs := startEnvtest(t)
	client := &realProbeClient{cs: cs}
	ctx := context.Background()

	const ns = "appdeploy-apply"
	createNamespace(t, cs, ns)

	envID := uuid.New()
	runnerID := uuid.New()
	name := apprunnerroute.BuildAppRunnerServiceName(envID)
	const joinToken = "runner-join-token"
	spec := AppRunnerApplySpec{
		Name:      name,
		RunnerID:  runnerID.String(),
		Namespace: ns,
		Labels: map[string]string{
			appRunnerLabelApp:           appRunnerLabelAppValue,
			appRunnerLabelEnvironmentID: envID.String(),
			appRunnerLabelRunnerID:      runnerID.String(),
		},
		Image:                "registry.example/dify-app-runner:test",
		ConfigYAML:           "server:\n  runtime_listen_addr: \":5001\"\n",
		Port:                 appRunnerPort,
		JoinToken:            joinToken,
		PluginDaemonEndpoint: "http://dify-plugin-daemon-svc.dify.svc:5002",
		PluginDaemonKey:      "plugin-daemon-key",
		CPU:                  6 * appdeploy.MilliCPUPerCore,
		CodeExecution:        testAppRunnerCodeExecutionSpec(),
	}

	if err := client.ApplyAppRunner(ctx, spec); err != nil {
		t.Fatalf("ApplyAppRunner: %v", err)
	}

	cm, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get configmap: %v", err)
	}
	if _, ok := cm.Data[appRunnerConfigKey]; !ok {
		t.Fatalf("configmap missing %s key", appRunnerConfigKey)
	}

	secret, err := cs.CoreV1().Secrets(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get secret: %v", err)
	}
	if got := string(secret.Data[appRunnerJoinTokenKey]); got != joinToken {
		t.Fatalf("secret join token = %q, want %q", got, joinToken)
	}
	if secret.Type != corev1.SecretTypeOpaque {
		t.Fatalf("secret type = %q, want Opaque", secret.Type)
	}

	deploy, err := cs.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get deployment: %v", err)
	}
	if deploy.Spec.Replicas == nil || *deploy.Spec.Replicas != 1 {
		t.Fatalf("deployment replicas = %v, want 1", deploy.Spec.Replicas)
	}
	containers := deploy.Spec.Template.Spec.Containers
	if len(containers) != 1 || containers[0].Image != spec.Image {
		t.Fatalf("deployment container image = %v, want %q", containers, spec.Image)
	}
	if len(containers[0].Ports) != 1 || containers[0].Ports[0].ContainerPort != appRunnerPort {
		t.Fatalf("deployment container port = %v, want %d", containers[0].Ports, appRunnerPort)
	}
	if got := containers[0].Resources.Requests.Cpu(); got == nil || got.String() != "6" {
		t.Fatalf("deployment cpu request = %v, want 6", got)
	}
	if got := containers[0].Resources.Limits.Cpu(); got == nil || got.String() != "6" {
		t.Fatalf("deployment cpu limit = %v, want 6", got)
	}

	svc, err := cs.CoreV1().Services(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get service: %v", err)
	}
	if svc.Spec.Type != corev1.ServiceTypeClusterIP {
		t.Fatalf("service type = %q, want ClusterIP", svc.Spec.Type)
	}
	if len(svc.Spec.Ports) != 1 || svc.Spec.Ports[0].Port != appRunnerPort {
		t.Fatalf("service ports = %v, want one port %d", svc.Spec.Ports, appRunnerPort)
	}

	resourceVersion := deploy.ResourceVersion
	if err := client.ApplyAppRunner(ctx, spec); err != nil {
		t.Fatalf("re-apply unchanged AppRunner: %v", err)
	}
	deploy, err = cs.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get unchanged deployment: %v", err)
	}
	if deploy.ResourceVersion != resourceVersion {
		t.Fatalf("unchanged deployment resource version = %s, want %s", deploy.ResourceVersion, resourceVersion)
	}

	deploy.Spec.Template.Spec.Containers[0].Resources.Requests[corev1.ResourceCPU] = resource.MustParse("10")
	deploy.Spec.Template.Spec.Containers[0].Resources.Limits[corev1.ResourceCPU] = resource.MustParse("10")
	if _, err := cs.AppsV1().Deployments(ns).Update(ctx, deploy, metav1.UpdateOptions{}); err != nil {
		t.Fatalf("mutate deployment cpu: %v", err)
	}
	if err := client.ApplyAppRunner(ctx, spec); err != nil {
		t.Fatalf("re-apply ApplyAppRunner: %v", err)
	}
	deploy, err = cs.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get deployment after re-apply: %v", err)
	}
	container := deploy.Spec.Template.Spec.Containers[0]
	if got := container.Resources.Requests.Cpu(); got == nil || got.String() != "6" {
		t.Fatalf("deployment cpu request after re-apply = %v, want 6", got)
	}
	if got := container.Resources.Limits.Cpu(); got == nil || got.String() != "6" {
		t.Fatalf("deployment cpu limit after re-apply = %v, want 6", got)
	}
}

func TestEnvtestReconcileIsolatedEnvironment(t *testing.T) {
	cs := startEnvtest(t)
	client := &realProbeClient{cs: cs}
	ctx := t.Context()

	const ns = "appdeploy-isolated-environment"
	createNamespace(t, cs, ns)

	spec := isolatedSpec(uuid.New())
	spec.Namespace = ns
	spec.CPU = 1500
	provisioner := isolatedProvisioner(client, fakeIsolatedDeployments{})
	if err := provisioner.ReconcileEnvironment(ctx, spec); err != nil {
		t.Fatalf("ReconcileEnvironment: %v", err)
	}

	deployments, err := cs.AppsV1().Deployments(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list deployments: %v", err)
	}
	if len(deployments.Items) != 0 {
		t.Fatalf("deployments = %d, want 0", len(deployments.Items))
	}
}

func TestEnvtestReconcileIsolatedRunners(t *testing.T) {
	cs := startEnvtest(t)
	client := &realProbeClient{cs: cs}
	ctx := t.Context()

	const ns = "appdeploy-isolated-runners"
	createNamespace(t, cs, ns)

	environmentID := uuid.New()
	target := isolatedTarget()
	spec := isolatedSpec(environmentID)
	spec.Namespace = ns
	provisioner := isolatedProvisioner(client, fakeIsolatedDeployments{targets: []biz.IsolatedDeploymentTarget{target}})
	if err := provisioner.ReconcileRunners(ctx, spec); err != nil {
		t.Fatalf("ReconcileRunners: %v", err)
	}

	name := apprunnerroute.BuildIsolatedAppRunnerName(environmentID, target.DeploymentID)
	deployment, err := cs.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get isolated deployment: %v", err)
	}
	resourceVersion := deployment.ResourceVersion
	if err := provisioner.ReconcileRunners(ctx, spec); err != nil {
		t.Fatalf("reconcile unchanged runners: %v", err)
	}
	deployment, err = cs.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get unchanged isolated deployment: %v", err)
	}
	if deployment.ResourceVersion != resourceVersion {
		t.Fatalf("unchanged deployment resource version = %s, want %s", deployment.ResourceVersion, resourceVersion)
	}
	pruner := isolatedProvisioner(client, fakeIsolatedDeployments{})
	if err := pruner.ReconcileRunners(ctx, spec); err != nil {
		t.Fatalf("prune isolated runners: %v", err)
	}
	if _, err := cs.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("get pruned deployment error = %v, want not found", err)
	}
}

func TestEnvtestExecutorBootstrap(t *testing.T) {
	cs := startEnvtest(t)
	ctx := context.Background()

	const ns = "appdeploy-executor"
	createNamespace(t, cs, ns)

	envID := uuid.New()
	exec := newBackendProvisionerForTest(
		func(biz.EnvironmentSpec) (ProbeClient, error) {
			return &realProbeClient{cs: cs}, nil
		},
		AppRunnerRuntimeConfig{
			ControlEndpoint:      "grpc.example:443",
			PluginManagerBaseURL: "http://plugin-manager:8084",
			PluginDaemonEndpoint: "http://dify-plugin-daemon-svc.dify.svc:5002",
			PluginDaemonKey:      "plugin-daemon-key",
			Image:                "registry.example/dify-app-runner:test",
			CodeExecution:        testCodeExecutionConfig(),
		},
		nil,
		newFakeRunnerJoinTokens(),
	)

	spec := biz.EnvironmentSpec{
		EnvironmentID: envID,
		RunnerID:      uuid.New(),
		Name:          "envtest",
		Mode:          appdeploy.EnvironmentModeShared,
		Namespace:     ns,
		CPU:           6 * appdeploy.MilliCPUPerCore,
	}
	if err := exec.CheckEnvironmentAccess(ctx, spec); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	// envtest runs no kubelet, so nothing here ever becomes ready — and reconcile
	// must not care. Applying the spec is the job; the runner proves the rest by
	// dialling in.
	if err := exec.ReconcileEnvironment(ctx, spec); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}

	name := apprunnerroute.BuildAppRunnerServiceName(envID)
	if _, err := cs.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{}); err != nil {
		t.Fatalf("executor should have applied the deployment: %v", err)
	}
}
