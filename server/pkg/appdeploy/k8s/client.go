package k8s

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

type ProbeClient interface {
	NamespaceExists(ctx context.Context, name string) (bool, error)
	ApplyAppRunner(ctx context.Context, spec AppRunnerApplySpec) error
	GetAppRunnerJoinToken(ctx context.Context, namespace, name string) (string, error)
	SetAppRunnerJoinToken(ctx context.Context, spec AppRunnerJoinTokenSpec) error
	DeleteAppRunner(ctx context.Context, spec AppRunnerDeleteSpec) error
	ListAppRunnerNames(ctx context.Context, spec AppRunnerListSpec) ([]string, error)
}

type ProbeClientFactory func(biz.EnvironmentSpec) (ProbeClient, error)

type AppRunnerApplySpec struct {
	Name                 string
	RunnerID             string
	Namespace            string
	Labels               map[string]string
	Annotations          map[string]string
	Image                string
	ConfigYAML           string
	Port                 int32
	JoinToken            string
	InnerSecret          string
	PluginDaemonEndpoint string
	PluginDaemonKey      string
	CPU                  appdeploy.MilliCPU
	MaxMemoryMiB         *int64
	ImagePullSecrets     []string
	Mode                 appdeploy.EnvironmentMode

	WorkerPoolSizeOverride int

	CodeExecution *AppRunnerCodeExecutionSpec
	Observability *AppRunnerObservabilitySpec

	MultimodalSendFormat string
}

type AppRunnerJoinTokenSpec struct {
	Name        string
	Namespace   string
	Labels      map[string]string
	Annotations map[string]string
	JoinToken   string
}

type AppRunnerListSpec struct {
	Namespace     string
	EnvironmentID uuid.UUID
}

type AppRunnerDeleteSpec struct {
	Name          string
	Namespace     string
	EnvironmentID uuid.UUID
}

type realProbeClient struct {
	cs kubernetes.Interface
}

func (r *realProbeClient) NamespaceExists(ctx context.Context, name string) (bool, error) {
	_, err := r.cs.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, mapK8sError(err)
	}
	return true, nil
}
func (r *realProbeClient) ApplyAppRunner(ctx context.Context, spec AppRunnerApplySpec) error {
	resources, err := newAppRunnerK8sResources(spec)
	if err != nil {
		return err
	}
	if err := applyConfigMap(ctx, r.cs, spec.Namespace, resources.ConfigMap); err != nil {
		return err
	}
	if err := applySecret(ctx, r.cs, spec.Namespace, resources.Secret); err != nil {
		return err
	}
	if err := applyDeployment(ctx, r.cs, spec.Namespace, resources.Deployment); err != nil {
		return err
	}
	if err := applyService(ctx, r.cs, spec.Namespace, resources.Service); err != nil {
		return err
	}
	return nil
}

func (r *realProbeClient) GetAppRunnerJoinToken(ctx context.Context, namespace, name string) (string, error) {
	secret, err := r.cs.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", mapK8sError(err)
	}
	return strings.TrimSpace(string(secret.Data[appRunnerJoinTokenKey])), nil
}

func (r *realProbeClient) SetAppRunnerJoinToken(ctx context.Context, spec AppRunnerJoinTokenSpec) error {
	secrets := r.cs.CoreV1().Secrets(spec.Namespace)
	secret, err := secrets.Get(ctx, spec.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = secrets.Create(ctx, &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:        spec.Name,
				Namespace:   spec.Namespace,
				Labels:      maps.Clone(spec.Labels),
				Annotations: maps.Clone(spec.Annotations),
			},
			Type: corev1.SecretTypeOpaque,
			Data: map[string][]byte{appRunnerJoinTokenKey: []byte(spec.JoinToken)},
		}, metav1.CreateOptions{})
		return mapK8sError(err)
	}
	if err != nil {
		return mapK8sError(err)
	}
	if !ownsAppRunnerJoinTokenSecret(secret.Labels, spec.Labels) {
		return fmt.Errorf("app runner join-token secret %s/%s is not owned by the requested runner", spec.Namespace, spec.Name)
	}
	if secret.Data == nil {
		secret.Data = make(map[string][]byte)
	}
	secret.Data[appRunnerJoinTokenKey] = []byte(spec.JoinToken)
	labels := copyStringMap(secret.Labels)
	maps.Copy(labels, spec.Labels)
	secret.Labels = labels
	annotations := copyStringMap(secret.Annotations)
	maps.Copy(annotations, spec.Annotations)
	secret.Annotations = annotations
	_, err = secrets.Update(ctx, secret, metav1.UpdateOptions{})
	return mapK8sError(err)
}

func ownsAppRunnerJoinTokenSecret(existing, desired map[string]string) bool {
	if existing[appRunnerLabelApp] != appRunnerLabelAppValue ||
		desired[appRunnerLabelApp] != appRunnerLabelAppValue {
		return false
	}
	for _, key := range []string{
		appRunnerLabelEnvironmentID,
		appRunnerLabelOwnerType,
		appRunnerLabelOwnerID,
		appRunnerLabelRunnerID,
	} {
		if desired[key] == "" || existing[key] != desired[key] {
			return false
		}
	}
	return true
}

func (r *realProbeClient) DeleteAppRunner(ctx context.Context, spec AppRunnerDeleteSpec) error {
	return deleteAppRunnerResources(ctx, r.cs, spec.Namespace, spec.Name, spec.EnvironmentID)
}

func (r *realProbeClient) ListAppRunnerNames(ctx context.Context, spec AppRunnerListSpec) ([]string, error) {
	selector := appRunnerLabelApp + "=" + appRunnerLabelAppValue +
		"," + appRunnerLabelEnvironmentID + "=" + spec.EnvironmentID.String()
	options := metav1.ListOptions{LabelSelector: selector}
	deployments, err := r.cs.AppsV1().Deployments(spec.Namespace).List(ctx, options)
	if err != nil {
		return nil, fmt.Errorf("list app runner deployments: %w", mapK8sError(err))
	}
	services, err := r.cs.CoreV1().Services(spec.Namespace).List(ctx, options)
	if err != nil {
		return nil, fmt.Errorf("list app runner services: %w", mapK8sError(err))
	}
	configMaps, err := r.cs.CoreV1().ConfigMaps(spec.Namespace).List(ctx, options)
	if err != nil {
		return nil, fmt.Errorf("list app runner configmaps: %w", mapK8sError(err))
	}
	secrets, err := r.cs.CoreV1().Secrets(spec.Namespace).List(ctx, options)
	if err != nil {
		return nil, fmt.Errorf("list app runner secrets: %w", mapK8sError(err))
	}

	names := make(map[string]struct{}, len(deployments.Items)+len(services.Items)+len(configMaps.Items)+len(secrets.Items))
	for i := range deployments.Items {
		names[deployments.Items[i].Name] = struct{}{}
	}
	for i := range services.Items {
		names[services.Items[i].Name] = struct{}{}
	}
	for i := range configMaps.Items {
		names[configMaps.Items[i].Name] = struct{}{}
	}
	for i := range secrets.Items {
		names[secrets.Items[i].Name] = struct{}{}
	}
	return slices.Sorted(maps.Keys(names)), nil
}

func NewProbeClientFactory() ProbeClientFactory {
	return func(spec biz.EnvironmentSpec) (ProbeClient, error) {
		cfg, err := rest.InClusterConfig()
		if err != nil {
			return nil, err
		}
		cs, err := kubernetes.NewForConfig(cfg)
		if err != nil {
			return nil, err
		}
		return &realProbeClient{cs: cs}, nil
	}
}

func mapK8sError(err error) error {
	switch {
	case apierrors.IsUnauthorized(err):
		return fmt.Errorf("%w: %w", biz.ErrK8sUnauthorized, err)
	case apierrors.IsForbidden(err):
		return fmt.Errorf("%w: %w", biz.ErrK8sForbidden, err)
	default:
		return err
	}
}
