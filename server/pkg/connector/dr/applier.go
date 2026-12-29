package dr

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"sort"
	"time"

	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	pluginClient "github.com/langgenius/dify-enterprise/pkg/client/clientset/versioned"
	"github.com/langgenius/dify-enterprise/pkg/connector/injection"
	"github.com/langgenius/dify-enterprise/pkg/kube/informers"
	dr "github.com/langgenius/dify-enterprise/pkg/plugin/dr"
	plugincrd "github.com/langgenius/dify-enterprise/pkg/plugincrd"
	"github.com/langgenius/dify-enterprise/pkg/util"

	corev1 "k8s.io/api/core/v1"
	kerr "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Applier handles CRD construction and K8s operations for the reconciler.
type Applier struct {
	conf      *config.Bootstrap
	namespace string
	dpClient  *pluginClient.Clientset
	informer  informers.GenericInformer[*plugincrdv1.DifyPlugin]
	logger    *slog.Logger
}

// applyInstance builds and creates/updates the DifyPlugin CRD from desired
// state and config. Idempotent: handles AlreadyExists and NotFound gracefully.
func (a *Applier) applyInstance(ctx context.Context, desired *dr.DesiredState, cfg *dr.DesiredConfig) error {
	if desired == nil {
		return fmt.Errorf("apply instance: desired state is nil")
	}
	if desired.ImageRef == nil || *desired.ImageRef == "" {
		return fmt.Errorf("apply instance %s: image ref is empty", desired.InstanceName)
	}

	dp := a.buildDifyPlugin(desired, cfg)

	// Try to get existing CRD from K8s.
	existing, err := a.informer.Get(a.namespace, desired.InstanceName)
	if err != nil {
		if !kerr.IsNotFound(err) {
			return fmt.Errorf("apply instance %s: get existing CRD: %w", desired.InstanceName, err)
		}
		existing = nil
	}

	if existing == nil {
		// Create the CRD.
		_, err := a.dpClient.EnterpriseV1().DifyPlugins(a.namespace).Create(ctx, a.withCreateAnnotations(dp), metav1.CreateOptions{})
		if err != nil {
			if kerr.IsAlreadyExists(err) {
				// Another reconciler created it; update instead.
				return a.updateExistingCRD(ctx, desired.InstanceName, dp)
			}
			return fmt.Errorf("apply instance %s: create CRD: %w", desired.InstanceName, err)
		}
		a.logger.Info("CRD created", "instance", desired.InstanceName)
		return nil
	}

	// Update the existing CRD.
	return a.updateExistingCRD(ctx, desired.InstanceName, dp)
}

// updateExistingCRD fetches the current CRD from the API server and updates
// its spec to match the desired state. Uses the live resource version to avoid
// conflicts.
func (a *Applier) updateExistingCRD(ctx context.Context, instanceName string, dp *plugincrdv1.DifyPlugin) error {
	live, err := a.dpClient.EnterpriseV1().DifyPlugins(a.namespace).Get(ctx, instanceName, metav1.GetOptions{})
	if err != nil {
		if kerr.IsNotFound(err) {
			// Was deleted between check and update; re-create.
			_, createErr := a.dpClient.EnterpriseV1().DifyPlugins(a.namespace).Create(ctx, a.withCreateAnnotations(dp), metav1.CreateOptions{})
			if createErr != nil && !kerr.IsAlreadyExists(createErr) {
				return fmt.Errorf("update instance %s: re-create after NotFound: %w", instanceName, createErr)
			}
			return nil
		}
		return fmt.Errorf("update instance %s: get live CRD: %w", instanceName, err)
	}

	// RolloutTime is a cluster-local trigger (restart nonce below, injection.ApplyToPlugins)
	// that desired state never carries; keep it so a pending rollout survives.
	dp.Spec.RolloutTime = live.Spec.RolloutTime

	// Skip the API call if the CRD already matches desired state.
	if a.crdMatchesDesired(live, dp) {
		return nil
	}

	// Capture the old restart nonce before overwriting annotations.
	oldNonce := live.Annotations["enterprise.dify.ai/restart-nonce"]

	// Apply desired spec onto the live object.
	live.Spec = dp.Spec
	live.Labels = util.MergeMaps(live.Labels, dp.Labels)
	if live.Annotations == nil {
		live.Annotations = make(map[string]string)
	}
	maps.Copy(live.Annotations, dp.Annotations)

	// Set RolloutTime when the restart nonce has changed so the CRD
	// controller triggers a Deployment rollout (it only checks RolloutTime).
	newNonce := dp.Annotations["enterprise.dify.ai/restart-nonce"]
	if newNonce != "" && newNonce != oldNonce {
		now := metav1.NewTime(time.Now())
		live.Spec.RolloutTime = &now
	}

	_, err = a.dpClient.EnterpriseV1().DifyPlugins(a.namespace).Update(ctx, live, metav1.UpdateOptions{})
	if err != nil {
		if kerr.IsConflict(err) {
			// Conflict on resource version; return error so the caller does
			// not record a false success in the observed table. The next
			// reconcile cycle will retry.
			return fmt.Errorf("update instance %s: resource version conflict, will retry: %w", instanceName, err)
		}
		return fmt.Errorf("update instance %s: update CRD: %w", instanceName, err)
	}
	a.logger.Info("CRD updated", "instance", instanceName)
	return nil
}

// withCreateAnnotations returns a copy of dp carrying the default scale-to-zero
// policy. Only used on create: an existing CR keeps whatever the user set on it.
func (a *Applier) withCreateAnnotations(dp *plugincrdv1.DifyPlugin) *plugincrdv1.DifyPlugin {
	created := dp.DeepCopy()
	stz := a.conf.GetScaleToZero()
	plugincrd.ApplyScaleToZeroDefault(created, stz.GetEnabled(), int(stz.GetIdleSeconds()))
	return created
}

// deleteInstanceCRD deletes the DifyPlugin CRD from K8s.
// deleteInstanceCRD deletes a DifyPlugin CRD by instance name.
// Idempotent: NotFound is not treated as an error.
func (a *Applier) deleteInstanceCRD(ctx context.Context, instanceName string) error {
	err := a.dpClient.EnterpriseV1().DifyPlugins(a.namespace).Delete(ctx, instanceName, metav1.DeleteOptions{})
	if err != nil {
		if kerr.IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("delete CRD %s: %w", instanceName, err)
	}
	a.logger.Info("CRD deleted", "instance", instanceName)
	return nil
}

// buildDifyPlugin constructs a DifyPlugin CRD spec from desired_state and
// desired_config. The CRD uses SkipBuild=true since the image is already
// built by the initial launch flow.
func (a *Applier) buildDifyPlugin(desired *dr.DesiredState, cfg *dr.DesiredConfig) *plugincrdv1.DifyPlugin {
	conf := a.conf
	imageRef := ""
	if desired.ImageRef != nil {
		imageRef = *desired.ImageRef
	}

	labels := map[string]string{
		plugincrd.LabelKeyPluginId:          desired.PluginID,
		plugincrd.LabelKeyRunner:            plugincrdv1.RunnerK8s,
		plugincrd.LabelKeyBuilder:           desired.Builder,
		plugincrd.LabelKeyPluginDisplayName: desired.DisplayName,
	}
	annotations := map[string]string{
		plugincrd.AnnoKeyPluginUniqueIdentifier: desired.PluginUID,
		plugincrd.AnnoKeyMetaVersion:            plugincrd.DifyPluginMetaVersion,
		plugincrd.AnnoKeyDRInstanceName:         desired.InstanceName,
		plugincrd.AnnoKeyManagedBy:              plugincrd.ManagedByDRReconciler,
	}
	// Propagate restart nonce so the K8s controller detects a spec change
	// and triggers a pod rollout on restart operations.
	if desired.RestartNonce != "" {
		annotations["enterprise.dify.ai/restart-nonce"] = desired.RestartNonce
	}
	fullLabels := util.MergeMaps(labels, conf.PluginScheduleInfo.Labels)

	// Parse env vars from config.
	envs := decodeEnvVars(cfg)

	// Parse resource requirements from config.
	resources := decodeResources(cfg, conf)

	// Determine replica count.
	replica := 1
	if cfg != nil && cfg.Replica > 0 {
		replica = cfg.Replica
	}

	// Build ingress config.
	var ingConf *plugincrdv1.IngressConfig
	if conf.Runner != nil && conf.Runner.K8S != nil {
		ic := conf.Runner.K8S.IngressConfig
		if ic.IngressClassName != "" && ic.Host != "" && ic.Protocol != "" {
			ingConf = &plugincrdv1.IngressConfig{
				IngressClassName: ic.IngressClassName,
				Host:             ic.Host,
				Protocol:         ic.Protocol,
			}
		}
	}

	// Extract runner config (nil-safe).
	var gatewayImage, daemonURL, runnerSecret, gatewayConfig string
	if conf.Runner != nil {
		gatewayImage = conf.Runner.GatewayImage
		daemonURL = conf.Runner.PluginDaemonPublicUrl
		runnerSecret = conf.Runner.Secret
		gatewayConfig = conf.Runner.PluginGatewayConfigName
	}

	dp := &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:        desired.InstanceName,
			Namespace:   a.namespace,
			Labels:      fullLabels,
			Annotations: annotations,
		},
		Spec: plugincrdv1.DifyPluginSpec{
			SkipBuild:            true,
			GatewayImage:         gatewayImage,
			CustomServiceAccount: conf.CustomServiceAccount,
			RunnerServiceAccount: conf.RunnerServiceAccount,
			NodeSelector:         conf.PluginScheduleInfo.NodeSelector,
			Affinity:             unmarshalAffinity(conf.PluginScheduleInfo.Affinity),
			Tolerations:          unmarshalTolerations(conf.PluginScheduleInfo.Tolerations),
			Resources:            resources,
			SecurityContext:      unmarshalSecurityContext(conf.SecurityContext),
			Runner: plugincrdv1.Runner{
				Name:      plugincrdv1.RunnerK8s,
				DaemonURL: daemonURL,
				Secret:    runnerSecret,
				K8sPod: plugincrdv1.K8sPod{
					Image:      imageRef,
					Replica:    replica,
					Ingress:    ingConf,
					Env:        envs,
					Injections: injection.FromConf(conf),
				},
				GatewayConfig: gatewayConfig,
			},
		},
	}

	// Set AWSCliImage if kaniko builder config is available.
	if conf.Builder != nil && conf.Builder.Kaniko != nil {
		dp.Spec.AWSCliImage = conf.Builder.Kaniko.AwsCliImage
	}

	return dp
}

// decodeEnvVars parses the env_json field from desired_config into K8s EnvVar
// objects. Returns an empty slice if config is nil or env_json is empty.
func decodeEnvVars(cfg *dr.DesiredConfig) []corev1.EnvVar {
	if cfg == nil || cfg.EnvJSON == "" {
		return nil
	}

	var m map[string]string
	if err := json.Unmarshal([]byte(cfg.EnvJSON), &m); err != nil {
		slog.Warn("failed to decode env_json", "error", err)
		return nil
	}

	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	envs := make([]corev1.EnvVar, 0, len(keys))
	for _, k := range keys {
		envs = append(envs, corev1.EnvVar{
			Name:  k,
			Value: m[k],
		})
	}
	return envs
}

// Resource key constants — aliases for the shared constants in pkg/plugin/dr.
const (
	resourceKeyCPURequest    = dr.ResourceKeyCPURequest
	resourceKeyCPULimit      = dr.ResourceKeyCPULimit
	resourceKeyMemoryRequest = dr.ResourceKeyMemoryRequest
	resourceKeyMemoryLimit   = dr.ResourceKeyMemoryLimit
)

// decodeResources parses the resource_json field from desired_config into K8s
// ResourceRequirements. Falls back to the bootstrap config's
// PluginScheduleInfo defaults if config is nil or resource_json is empty.
func decodeResources(cfg *dr.DesiredConfig, conf *config.Bootstrap) corev1.ResourceRequirements {
	if cfg == nil || cfg.ResourceJSON == "" {
		return readResourcesFromConf(conf)
	}

	var m map[string]string
	if err := json.Unmarshal([]byte(cfg.ResourceJSON), &m); err != nil {
		slog.Warn("failed to decode resource_json", "error", err)
		return readResourcesFromConf(conf)
	}

	if len(m) == 0 {
		return readResourcesFromConf(conf)
	}

	res := corev1.ResourceRequirements{
		Limits:   make(corev1.ResourceList),
		Requests: make(corev1.ResourceList),
	}
	if val, ok := m[resourceKeyCPURequest]; ok {
		qty, err := resource.ParseQuantity(val)
		if err == nil {
			res.Requests[corev1.ResourceCPU] = qty
		}
	}
	if val, ok := m[resourceKeyCPULimit]; ok {
		qty, err := resource.ParseQuantity(val)
		if err == nil {
			res.Limits[corev1.ResourceCPU] = qty
		}
	}
	if val, ok := m[resourceKeyMemoryRequest]; ok {
		qty, err := resource.ParseQuantity(val)
		if err == nil {
			res.Requests[corev1.ResourceMemory] = qty
		}
	}
	if val, ok := m[resourceKeyMemoryLimit]; ok {
		qty, err := resource.ParseQuantity(val)
		if err == nil {
			res.Limits[corev1.ResourceMemory] = qty
		}
	}
	return res
}

// readResourcesFromConf reads default resource requirements from the bootstrap
// config. Mirrors the readResources function in the server package.
// Invalid values fall back to sensible defaults to avoid panicking.
func readResourcesFromConf(conf *config.Bootstrap) corev1.ResourceRequirements {
	c := conf.PluginScheduleInfo

	defaultLimitCPU := resource.MustParse("1000m")
	defaultLimitMem := resource.MustParse("500Mi")
	defaultReqCPU := resource.MustParse("100m")
	defaultReqMem := resource.MustParse("50Mi")

	var limits, requests corev1.ResourceList
	if c.Limits == nil {
		limits = corev1.ResourceList{
			corev1.ResourceCPU:    defaultLimitCPU,
			corev1.ResourceMemory: defaultLimitMem,
		}
	} else {
		limits = corev1.ResourceList{
			corev1.ResourceCPU:    parseQuantityOrDefault(c.Limits.Cpu, defaultLimitCPU),
			corev1.ResourceMemory: parseQuantityOrDefault(c.Limits.Memory, defaultLimitMem),
		}
		if c.Limits.EphemeralStorage != "" {
			if q, err := resource.ParseQuantity(c.Limits.EphemeralStorage); err == nil {
				limits[corev1.ResourceEphemeralStorage] = q
			} else {
				slog.Warn("invalid limits.ephemeral_storage, skipped", "value", c.Limits.EphemeralStorage, "error", err)
			}
		}
	}
	if c.Requests == nil {
		requests = corev1.ResourceList{
			corev1.ResourceCPU:    defaultReqCPU,
			corev1.ResourceMemory: defaultReqMem,
		}
	} else {
		requests = corev1.ResourceList{
			corev1.ResourceCPU:    parseQuantityOrDefault(c.Requests.Cpu, defaultReqCPU),
			corev1.ResourceMemory: parseQuantityOrDefault(c.Requests.Memory, defaultReqMem),
		}
		if c.Requests.EphemeralStorage != "" {
			if q, err := resource.ParseQuantity(c.Requests.EphemeralStorage); err == nil {
				requests[corev1.ResourceEphemeralStorage] = q
			} else {
				slog.Warn("invalid requests.ephemeral_storage, skipped", "value", c.Requests.EphemeralStorage, "error", err)
			}
		}
	}
	return corev1.ResourceRequirements{
		Limits:   limits,
		Requests: requests,
	}
}

func parseQuantityOrDefault(s string, fallback resource.Quantity) resource.Quantity {
	q, err := resource.ParseQuantity(s)
	if err != nil {
		slog.Warn("invalid resource quantity, using default", "value", s, "default", fallback.String(), "error", err)
		return fallback
	}
	return q
}

// crdMatchesDesired returns true if the live CRD already matches the desired
// spec, labels, and annotations — meaning an update would be a no-op.
func (a *Applier) crdMatchesDesired(live, desired *plugincrdv1.DifyPlugin) bool {
	if !reflect.DeepEqual(live.Spec, desired.Spec) {
		return false
	}
	// Check all desired labels are present with correct values.
	for k, v := range desired.Labels {
		if live.Labels[k] != v {
			return false
		}
	}
	// Check all desired annotations are present with correct values.
	for k, v := range desired.Annotations {
		if live.Annotations[k] != v {
			return false
		}
	}
	return true
}
