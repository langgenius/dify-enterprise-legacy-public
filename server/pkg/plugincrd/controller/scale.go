package controller

import (
	"context"
	"fmt"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	appsv1 "k8s.io/api/apps/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
)

// syncScaleStatus updates status fields used by the DifyPlugin scale subresource (kubectl scale, HPA).
func syncScaleStatus(ctx context.Context, client client.Client, plg *plugincrdv1.DifyPlugin) error {
	var dep = &appsv1.Deployment{}
	err := client.Get(ctx, types.NamespacedName{
		Namespace: plg.Namespace,
		Name:      plg.Name,
	}, dep)
	if err != nil {
		if kerrors.IsNotFound(err) {
			return nil
		}
		return err
	}
	if plg.Spec.Runner.Name != plugincrdv1.RunnerK8s || dep.Spec.Selector == nil {
		return nil
	}
	plg.Status.Replicas = dep.Status.Replicas
	plg.Status.Selector = metav1.FormatLabelSelector(dep.Spec.Selector)
	return nil
}

// set status if necessary
// return true if scale is performed
// scale only the replicas, do not update anything else!
func (r *DifyPluginReconciler) scaleIfRequired(ctx context.Context, plg *plugincrdv1.DifyPlugin) (bool, error) {
	dep, err := r.getDeploy(ctx, plg)
	if err != nil {
		return false, err
	}

	if *dep.Spec.Replicas != int32(plg.Spec.Runner.K8sPod.Replica) {
		log.FromContext(ctx).Info("scale dify plugin", "name", plg.Name, "targetReplica", plg.Spec.Runner.K8sPod.Replica, "currentReplica", *dep.Spec.Replicas)
		err = r.Client.Patch(ctx, dep, client.RawPatch(types.MergePatchType, fmt.Appendf(nil, `{"spec":{"replicas":%d}}`, plg.Spec.Runner.K8sPod.Replica)))
		if err != nil {
			return false, err
		}
		plg.Status.State = plugincrdv1.PluginStateScaling
		plg.Status.Ready = "false"
		return true, nil
	}
	return false, nil
}
