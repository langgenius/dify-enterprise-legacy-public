package k8s

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

const (
	appRunnerConfigKey       = "config.yaml"
	appRunnerConfigMountPath = "/etc/dify-app-runner"
	appRunnerJoinTokenKey    = "join-token"
	appRunnerInnerSecretKey  = "inner-secret"
	appRunnerPluginDaemonKey = "plugin-daemon-key"
	appRunnerOTLPAuthKey     = "otlp-auth"
	appRunnerCodeAPIKeyKey   = "code-execution-api-key"

	appRunnerOTLPAuthEnvName = "APP_RUNNER_OTLP_AUTH"
	appRunnerIDEnvName       = "APP_RUNNER_ID"

	appRunnerInnerSecretEnvName = "APP_RUNNER_INNER_SECRET"

	appRunnerCodeEndpointEnvName = "APPRUNNER_CODE_EXECUTION_ENDPOINT"
	appRunnerCodeAPIKeyEnvName   = "APPRUNNER_CODE_EXECUTION_API_KEY"

	appRunnerSlimDaemonAddrEnvName = "APPRUNNER_SLIM_DAEMON_ADDR"
	appRunnerSlimDaemonKeyEnvName  = "APPRUNNER_SLIM_DAEMON_KEY"

	// multimodalSendFormatEnvName keeps Dify's own name because the worker reads
	// it as Dify does; the runner only carries it from the enterprise process
	// down to the forked workers, which inherit this container's environment.
	multimodalSendFormatEnvName = "MULTIMODAL_SEND_FORMAT"

	// appRunnerConfigChecksumKey and appRunnerSecretChecksumKey carry a hash of
	// the rendered ConfigMap and Secret content on the pod template so any change
	// to either produces a template diff, forcing the Deployment update to roll
	// pods. Without this, ConfigMap/Secret changes during reconcile never reach
	// running pods, which read --conf and env-from-secret only at process start.
	appRunnerConfigChecksumKey = "appdeploy.dify.ai/config-checksum"
	appRunnerSecretChecksumKey = "appdeploy.dify.ai/secret-checksum"
)

// Keep this resource set symmetric between apply and teardown.
type appRunnerK8sResources struct {
	ConfigMap  *corev1.ConfigMap
	Secret     *corev1.Secret
	Deployment *appsv1.Deployment
	Service    *corev1.Service
}

func newAppRunnerK8sResources(spec AppRunnerApplySpec) (appRunnerK8sResources, error) {
	labels := copyStringMap(spec.Labels)
	selectorLabels := appRunnerSelectorLabels(labels)
	annotations := copyStringMap(spec.Annotations)
	replicas := int32(1)
	mode := int32(420)
	cpuRequest := appRunnerCPUQuantity(spec.CPU)
	cpuLimit := cpuRequest.DeepCopy()
	if spec.Mode == appdeploy.EnvironmentModeIsolated {
		cpuRequest, cpuLimit = isolatedRunnerCPUQuantities(spec.CPU)
	}
	memReq, memLim := appRunnerMemoryQuantities(spec.CPU, spec.MaxMemoryMiB, spec.WorkerPoolSizeOverride)
	configYAML := spec.ConfigYAML
	if strings.TrimSpace(configYAML) == "" {
		return appRunnerK8sResources{}, fmt.Errorf("app-runner config is required")
	}
	if strings.TrimSpace(spec.JoinToken) == "" {
		return appRunnerK8sResources{}, fmt.Errorf("app-runner join token is required")
	}
	if _, err := uuid.Parse(spec.RunnerID); err != nil {
		return appRunnerK8sResources{}, fmt.Errorf("app-runner runner id is invalid: %w", err)
	}
	if strings.TrimSpace(spec.PluginDaemonEndpoint) == "" {
		return appRunnerK8sResources{}, fmt.Errorf("app-runner plugin daemon endpoint is required")
	}
	if strings.TrimSpace(spec.PluginDaemonKey) == "" {
		return appRunnerK8sResources{}, fmt.Errorf("app-runner plugin daemon key is required")
	}
	codeExecution, err := requireCodeExecutionSpec(spec.CodeExecution)
	if err != nil {
		return appRunnerK8sResources{}, err
	}
	secretData := map[string][]byte{
		appRunnerJoinTokenKey:    []byte(spec.JoinToken),
		appRunnerPluginDaemonKey: []byte(spec.PluginDaemonKey),
		appRunnerCodeAPIKeyKey:   []byte(codeExecution.APIKey),
	}
	if spec.InnerSecret != "" {
		secretData[appRunnerInnerSecretKey] = []byte(spec.InnerSecret)
	}
	if obs := spec.Observability; obs != nil && obs.Enabled && obs.OTLPAuthHeader != "" {
		secretData[appRunnerOTLPAuthKey] = []byte(obs.OTLPAuthHeader)
	}
	podAnnotations := map[string]string{
		appRunnerConfigChecksumKey: checksumConfig(configYAML),
		appRunnerSecretChecksumKey: checksumSecret(secretData),
	}
	return appRunnerK8sResources{
		ConfigMap: &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:        spec.Name,
				Namespace:   spec.Namespace,
				Labels:      labels,
				Annotations: annotations,
			},
			Data: map[string]string{
				appRunnerConfigKey: configYAML,
			},
		},
		Secret: &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:        spec.Name,
				Namespace:   spec.Namespace,
				Labels:      labels,
				Annotations: annotations,
			},
			Type: corev1.SecretTypeOpaque,
			Data: secretData,
		},
		Deployment: &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:        spec.Name,
				Namespace:   spec.Namespace,
				Labels:      labels,
				Annotations: annotations,
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Selector: &metav1.LabelSelector{MatchLabels: selectorLabels},
				Strategy: appsv1.DeploymentStrategy{Type: appsv1.RecreateDeploymentStrategyType},
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: labels, Annotations: podAnnotations},
					Spec: corev1.PodSpec{
						ImagePullSecrets: appRunnerImagePullSecrets(spec.ImagePullSecrets),
						Containers: []corev1.Container{
							{
								Name:  "app-runner",
								Image: spec.Image,
								// tini reaps the fork-server's orphans; an explicit Command
								// bypasses the image entrypoint, so it must route through it.
								Command: []string{"/usr/bin/tini", "--", "/app/app-runner"},
								Args:    []string{"server", "start", "--conf", appRunnerConfigMountPath + "/" + appRunnerConfigKey},
								Ports:   []corev1.ContainerPort{{Name: "http", ContainerPort: spec.Port}},
								ReadinessProbe: &corev1.Probe{ProbeHandler: corev1.ProbeHandler{
									HTTPGet: &corev1.HTTPGetAction{Path: "/readyz", Port: intstr.FromString("http")},
								}},
								Env: appRunnerContainerEnv(spec, codeExecution),
								VolumeMounts: []corev1.VolumeMount{
									{Name: "config", MountPath: appRunnerConfigMountPath, ReadOnly: true},
								},
								Resources: corev1.ResourceRequirements{
									Requests: corev1.ResourceList{
										corev1.ResourceCPU:    cpuRequest,
										corev1.ResourceMemory: memReq,
									},
									Limits: corev1.ResourceList{
										corev1.ResourceCPU:    cpuLimit,
										corev1.ResourceMemory: memLim,
									},
								},
							},
						},
						Volumes: []corev1.Volume{
							{
								Name: "config",
								VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{
									LocalObjectReference: corev1.LocalObjectReference{Name: spec.Name},
									DefaultMode:          &mode,
								}},
							},
						},
					},
				},
			},
		},
		Service: &corev1.Service{
			ObjectMeta: metav1.ObjectMeta{
				Name:        spec.Name,
				Namespace:   spec.Namespace,
				Labels:      labels,
				Annotations: annotations,
			},
			Spec: corev1.ServiceSpec{
				Type:     corev1.ServiceTypeClusterIP,
				Selector: selectorLabels,
				Ports: []corev1.ServicePort{
					{Name: "http", Port: spec.Port, TargetPort: intstr.FromInt32(spec.Port)},
				},
			},
		},
	}, nil
}

func appRunnerImagePullSecrets(names []string) []corev1.LocalObjectReference {
	if len(names) == 0 {
		return nil
	}
	refs := make([]corev1.LocalObjectReference, 0, len(names))
	for _, name := range names {
		refs = append(refs, corev1.LocalObjectReference{Name: name})
	}
	return refs
}

func appRunnerCPUQuantity(cpu appdeploy.MilliCPU) resource.Quantity {
	return *resource.NewMilliQuantity(int64(cpu), resource.DecimalSI)
}

// isolatedRunnerCPURequestWeight is what an isolated runner reserves from the
// scheduler, deliberately far below what it may burst to: the revisions of one
// deployment overlap during a cutover, and reserving each one's full share would
// demand standing capacity for a peak that lasts seconds.
const isolatedRunnerCPURequestWeight appdeploy.MilliCPU = 500

// isolatedRunnerCPUQuantities sizes one isolated runner from its deployment's
// share of the environment pool. The reservation is capped at that share:
// Kubernetes rejects a pod whose request exceeds its limit, and a share smaller
// than the reservation weight is a legitimate allocation rather than an error.
func isolatedRunnerCPUQuantities(share appdeploy.MilliCPU) (resource.Quantity, resource.Quantity) {
	return appRunnerCPUQuantity(min(isolatedRunnerCPURequestWeight, share)),
		appRunnerCPUQuantity(share)
}

func appRunnerMemoryQuantities(
	cpu appdeploy.MilliCPU,
	maxMiB *int64,
	workerPoolOverride int,
) (request, limit resource.Quantity) {
	const mib = int64(1) << 20
	requestMiB, limitMiB := biz.ResolveRunnerMemory(cpu, maxMiB, workerPoolOverride)
	return *resource.NewQuantity(requestMiB*mib, resource.BinarySI),
		*resource.NewQuantity(limitMiB*mib, resource.BinarySI)
}

func checksumConfig(configYAML string) string {
	sum := sha256.Sum256([]byte(configYAML))
	return hex.EncodeToString(sum[:])
}

func checksumSecret(data map[string][]byte) string {
	h := sha256.New()
	for _, k := range slices.Sorted(maps.Keys(data)) {
		_, _ = h.Write([]byte(k))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write(data[k])
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// appRunnerContainerEnv builds the env block for the app-runner container.
// The runner join token and code execution API key are always injected from the Secret.
// When observability has an OTLP auth value, APP_RUNNER_OTLP_AUTH is injected
// from the same Secret.
func appRunnerContainerEnv(spec AppRunnerApplySpec, codeExecution *AppRunnerCodeExecutionSpec) []corev1.EnvVar {
	env := []corev1.EnvVar{
		{
			Name:  appRunnerIDEnvName,
			Value: spec.RunnerID,
		},
		{
			Name: "APP_RUNNER_CONTROL_JOIN_TOKEN",
			ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: spec.Name},
				Key:                  appRunnerJoinTokenKey,
			}},
		},
		{
			Name:  appRunnerCodeEndpointEnvName,
			Value: codeExecution.Endpoint,
		},
		{
			Name: appRunnerCodeAPIKeyEnvName,
			ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: spec.Name},
				Key:                  appRunnerCodeAPIKeyKey,
			}},
		},
	}

	if spec.InnerSecret != "" {
		env = append(env, corev1.EnvVar{
			Name: appRunnerInnerSecretEnvName,
			ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: spec.Name},
				Key:                  appRunnerInnerSecretKey,
			}},
		})
	}

	if obs := spec.Observability; obs != nil && obs.Enabled && obs.OTLPAuthHeader != "" {
		env = append(env, corev1.EnvVar{
			Name: appRunnerOTLPAuthEnvName,
			ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: spec.Name},
				Key:                  appRunnerOTLPAuthKey,
			}},
		})
	}

	env = append(env,
		corev1.EnvVar{
			Name:  appRunnerSlimDaemonAddrEnvName,
			Value: spec.PluginDaemonEndpoint,
		},
		corev1.EnvVar{
			Name: appRunnerSlimDaemonKeyEnvName,
			ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: spec.Name},
				Key:                  appRunnerPluginDaemonKey,
			}},
		},
	)

	if spec.MultimodalSendFormat != "" {
		env = append(env, corev1.EnvVar{
			Name:  multimodalSendFormatEnvName,
			Value: spec.MultimodalSendFormat,
		})
	}

	return env
}

func requireCodeExecutionSpec(spec *AppRunnerCodeExecutionSpec) (*AppRunnerCodeExecutionSpec, error) {
	if spec == nil {
		return nil, fmt.Errorf("app-runner code execution config is required")
	}
	endpoint := strings.TrimSpace(spec.Endpoint)
	if endpoint == "" {
		return nil, fmt.Errorf("app-runner code execution endpoint is required")
	}
	apiKey := strings.TrimSpace(spec.APIKey)
	if apiKey == "" {
		return nil, fmt.Errorf("app-runner code execution api key is required")
	}
	return &AppRunnerCodeExecutionSpec{
		Endpoint: endpoint,
		APIKey:   apiKey,
	}, nil
}

func copyStringMap(in map[string]string) map[string]string {
	if in == nil {
		return map[string]string{}
	}
	return maps.Clone(in)
}

func appRunnerSelectorLabels(labels map[string]string) map[string]string {
	selector := map[string]string{
		appRunnerLabelRunnerID: labels[appRunnerLabelRunnerID],
	}
	return selector
}
