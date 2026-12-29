package plugincrd

import (
	"context"
	"errors"
	"fmt"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/common"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/client/clientset/versioned"
	"github.com/langgenius/dify-enterprise/pkg/kube/informers"
	"github.com/langgenius/dify-enterprise/pkg/util/slice"
	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
)

type PluginConfig struct {
	Resources *v1.ResourceRequirements `json:"resources"`
	Replicas  *int                     `json:"replicas"`
	Env       *[]v1.EnvVar             `json:"env"` // only name-value pair is supported
}

type PluginResourceManager interface {
	GetPlugin(ctx context.Context, namespace string, pluginInstance string) (*plugincrdv1.DifyPlugin, error)
	DeleteDifyPlugin(ctx context.Context, namespace string, pluginInstance string) error
	PatchPluginConfig(ctx context.Context, p *plugincrdv1.DifyPlugin, config PluginConfig) error
	GetDeployment(ctx context.Context, p *plugincrdv1.DifyPlugin) (*appsv1.Deployment, error)
	ListDifyPlugins(pluginUniqueIdentifier string) ([]*plugincrdv1.DifyPlugin, error)
	ListAllDifyPlugins() ([]*plugincrdv1.DifyPlugin, error)
	DeleteDifyPlugins(ctx context.Context, pluginUniqueIdentifier string) error
	ListBuilderPods(p *plugincrdv1.DifyPlugin) ([]*v1.Pod, error)
	ListRunnerPods(p *plugincrdv1.DifyPlugin) ([]*v1.Pod, error)
	RestartPlugin(ctx context.Context, p *plugincrdv1.DifyPlugin) error
	AnnotatePlugin(ctx context.Context, p *plugincrdv1.DifyPlugin, key string, value string) error
}

type pluginResourceManager struct {
	podInformer informers.GenericInformer[*v1.Pod]
	dpInformer  informers.GenericInformer[*plugincrdv1.DifyPlugin]
	ClientSet   *kubernetes.Clientset
	dpClientSet *versioned.Clientset
}

func applyConfig(dp *plugincrdv1.DifyPlugin, config PluginConfig) *plugincrdv1.DifyPlugin {
	ret := dp.DeepCopy()
	if config.Resources != nil {
		config.Resources.DeepCopyInto(&ret.Spec.Resources)
	}
	if config.Replicas != nil {
		ret.Spec.Runner.K8sPod.Replica = *config.Replicas
	}
	if config.Env != nil {
		ret.Spec.Runner.K8sPod.Env = *config.Env
	}
	return ret
}

func (m *pluginResourceManager) GetPlugin(ctx context.Context, namespace string, pluginInstance string) (*plugincrdv1.DifyPlugin, error) {
	dp, err := m.dpInformer.Get(namespace, pluginInstance)
	if err != nil {
		return nil, err
	}
	return dp, nil
}

func (m *pluginResourceManager) AnnotatePlugin(ctx context.Context, p *plugincrdv1.DifyPlugin, key string, value string) error {
	_, err := m.dpClientSet.EnterpriseV1().DifyPlugins(p.Namespace).Patch(
		ctx,
		p.Name,
		types.MergePatchType,
		fmt.Appendf(nil, `{"metadata":{"annotations":{"%s":"%s"}}}`, key, value),
		metav1.PatchOptions{},
	)
	if err != nil {
		return err
	}
	return nil
}

// PatchPluginConfig implements PluginResourceManager.
func (m *pluginResourceManager) PatchPluginConfig(ctx context.Context, p *plugincrdv1.DifyPlugin, config PluginConfig) error {
	dp := applyConfig(p, config)
	_, err := m.dpClientSet.EnterpriseV1().DifyPlugins(dp.Namespace).Update(ctx, dp, metav1.UpdateOptions{})
	if err != nil {
		return err
	}
	return nil
}

func (m *pluginResourceManager) GetDeployment(ctx context.Context, p *plugincrdv1.DifyPlugin) (*appsv1.Deployment, error) {
	deployment, err := m.ClientSet.AppsV1().Deployments(p.Namespace).Get(ctx, p.Name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return deployment, nil
}

func (m *pluginResourceManager) ListDifyPlugins(pluginUniqueIdentifier string) ([]*plugincrdv1.DifyPlugin, error) {
	return m.dpInformer.QueryByAnnotations(map[string]string{AnnoKeyPluginUniqueIdentifier: pluginUniqueIdentifier})
}

func (m *pluginResourceManager) ListAllDifyPlugins() ([]*plugincrdv1.DifyPlugin, error) {
	return m.dpInformer.List()
}

func (m *pluginResourceManager) DeleteDifyPlugins(ctx context.Context, pluginUniqueIdentifier string) error {
	dps, err := m.ListDifyPlugins(pluginUniqueIdentifier)
	if err != nil {
		return err
	}
	return deleteDifyPlugins(ctx, dps, func(ctx context.Context, namespace, name string) error {
		return m.dpClientSet.EnterpriseV1().DifyPlugins(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	})
}

// deleteDifyPlugins tries every instance and reports all failures together. An instance that is
// already gone counts as deleted: the list comes from the informer cache, which can lag behind a
// deletion. Stopping at the first error would leave the remaining instances running, and by then
// the daemon has already dropped the version, so the console can no longer retry the uninstall.
func deleteDifyPlugins(ctx context.Context, dps []*plugincrdv1.DifyPlugin, deleteOne func(ctx context.Context, namespace, name string) error) error {
	var errs []error
	for _, dp := range dps {
		if err := deleteOne(ctx, dp.Namespace, dp.Name); err != nil && !apierrors.IsNotFound(err) {
			errs = append(errs, fmt.Errorf("delete DifyPlugin %s/%s: %w", dp.Namespace, dp.Name, err))
		}
	}
	return errors.Join(errs...)
}

func (m *pluginResourceManager) listManagedPods(p *plugincrdv1.DifyPlugin) ([]*v1.Pod, error) {
	instanceName := p.Name
	pods, err := m.podInformer.QueryByLabels(map[string]string{LabelKeyPluginInstanceName: instanceName})
	if err != nil {
		return nil, err
	}
	return pods, nil
}

// there should be one or zero pod in most cases
// but always try to treat it as a list
func (m *pluginResourceManager) ListBuilderPods(p *plugincrdv1.DifyPlugin) ([]*v1.Pod, error) {
	pods, err := m.listManagedPods(p)
	if err != nil {
		return nil, err
	}
	return slice.Filter(pods, func(pod *v1.Pod) bool {
		for _, ref := range pod.OwnerReferences {
			if ref.Kind == "Job" {
				return true
			}
		}
		return false
	}), nil
}

func (m *pluginResourceManager) ListRunnerPods(p *plugincrdv1.DifyPlugin) ([]*v1.Pod, error) {
	pods, err := m.listManagedPods(p)
	if err != nil {
		return nil, err
	}
	return slice.Filter(pods, func(pod *v1.Pod) bool {
		for _, ref := range pod.OwnerReferences {
			if ref.Kind == "ReplicaSet" {
				return true
			}
		}
		return false
	}), nil
}

func (m *pluginResourceManager) RestartPlugin(ctx context.Context, p *plugincrdv1.DifyPlugin) error {
	_, err := m.dpClientSet.EnterpriseV1().DifyPlugins(p.Namespace).Patch(
		ctx, p.Name, types.MergePatchType, fmt.Appendf(nil, `{"spec":{"rolloutTime":"%s"}}`, time.Now().Format(time.RFC3339)), metav1.PatchOptions{},
	)
	if err != nil {
		return err
	}
	return nil
}

func (m *pluginResourceManager) DeleteDifyPlugin(ctx context.Context, namespace string, pluginInstance string) error {
	err := m.dpClientSet.EnterpriseV1().DifyPlugins(namespace).Delete(ctx, pluginInstance, metav1.DeleteOptions{})
	if err != nil {
		return err
	}
	return nil
}

type noopPluginResourceManager struct {
}

// AnnotatePlugin implements PluginResourceManager.
func (n *noopPluginResourceManager) AnnotatePlugin(ctx context.Context, p *plugincrdv1.DifyPlugin, key string, value string) error {
	return nil
}

// ListBuilderPods implements PluginResourceManager.
func (n *noopPluginResourceManager) ListBuilderPods(p *plugincrdv1.DifyPlugin) ([]*v1.Pod, error) {
	return nil, nil
}

// ListRunnerPods implements PluginResourceManager.
func (n *noopPluginResourceManager) ListRunnerPods(p *plugincrdv1.DifyPlugin) ([]*v1.Pod, error) {
	return nil, nil
}

// RestartPlugin implements PluginResourceManager.
func (n *noopPluginResourceManager) RestartPlugin(ctx context.Context, p *plugincrdv1.DifyPlugin) error {
	return nil
}

// DeleteDifyPlugins implements PluginResourceManager.
func (n *noopPluginResourceManager) DeleteDifyPlugins(ctx context.Context, pluginUniqueIdentifier string) error {
	return nil
}

// GetDeployment implements PluginResourceManager.
func (n *noopPluginResourceManager) GetDeployment(ctx context.Context, p *plugincrdv1.DifyPlugin) (*appsv1.Deployment, error) {
	return nil, nil
}

// GetPlugin implements PluginResourceManager.
func (n *noopPluginResourceManager) GetPlugin(ctx context.Context, namespace string, pluginInstance string) (*plugincrdv1.DifyPlugin, error) {
	return nil, nil
}

// ListAllDifyPlugins implements PluginResourceManager.
func (n *noopPluginResourceManager) ListAllDifyPlugins() ([]*plugincrdv1.DifyPlugin, error) {
	return nil, nil
}

// ListDifyPlugins implements PluginResourceManager.
func (n *noopPluginResourceManager) ListDifyPlugins(pluginUniqueIdentifier string) ([]*plugincrdv1.DifyPlugin, error) {
	return nil, nil
}

// PatchPluginConfig implements PluginResourceManager.
func (n *noopPluginResourceManager) PatchPluginConfig(ctx context.Context, p *plugincrdv1.DifyPlugin, config PluginConfig) error {
	return nil
}

// DeleteDifyPlugin implements PluginResourceManager.
func (n *noopPluginResourceManager) DeleteDifyPlugin(ctx context.Context, namespace string, pluginInstance string) error {
	return nil
}

func NewPluginResourceManager(
	podInformer informers.GenericInformer[*v1.Pod],
	dpInformer informers.GenericInformer[*plugincrdv1.DifyPlugin],
	clientSet *kubernetes.Clientset,
	dpClientSet *versioned.Clientset,
	features *conf.Environment,
) PluginResourceManager {
	if !features.K8S.Enabled {
		return &noopPluginResourceManager{}
	}
	return &pluginResourceManager{
		podInformer: podInformer,
		dpInformer:  dpInformer,
		ClientSet:   clientSet,
		dpClientSet: dpClientSet,
	}
}

func NewNoopPluginResourceManager() PluginResourceManager {
	return &noopPluginResourceManager{}
}
