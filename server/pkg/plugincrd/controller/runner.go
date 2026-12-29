package controller

import (
	"context"
	"fmt"

	"github.com/langgenius/dify-enterprise/pkg/kube/controllerutils"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd/manifest"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"

	kerrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *DifyPluginReconciler) configure(ctx context.Context, plg *plugincrdv1.DifyPlugin) error {
	var waitingForCreate = []client.Object{}

	cm, err := r.ManifestGenerator.GenerateRunnerConfigMap(ctx, plg)
	if err != nil {
		return err
	}

	waitingForCreate = append(waitingForCreate, cm)

	for _, v := range waitingForCreate {
		err = controllerutils.Create(ctx, r.Client, plg, v, true, true)
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *DifyPluginReconciler) run(ctx context.Context, plg *plugincrdv1.DifyPlugin) error {

	var waitingForCreate = []client.Object{}
	dep, err := r.ManifestGenerator.GenerateDeployment(ctx, plg)
	if err != nil {
		return err
	}

	waitingForCreate = append(waitingForCreate, dep)
	svc, err := r.ManifestGenerator.GenerateService(ctx, plg)
	if err != nil {
		return err
	}
	if svc != nil {
		waitingForCreate = append(waitingForCreate, svc)
	}

	ing, err := r.ManifestGenerator.GenerateIngress(ctx, plg)
	if err != nil {
		return err
	}
	if ing != nil {
		waitingForCreate = append(waitingForCreate, ing)
	}

	for _, v := range waitingForCreate {
		err = controllerutils.Create(ctx, r.Client, plg, v, true, true)
		if err != nil {
			return err
		}
	}
	return nil
}

type runnerEndpoint struct {
	endpoint         string
	ready            bool
	waiting          bool
	imagePullWaiting bool
}

func isDeployReady(ctx context.Context, deploy *appsv1.Deployment) bool {
	replicaAvailable := deploy.Status.ReadyReplicas == *deploy.Spec.Replicas
	replicaUpdated := deploy.Status.UpdatedReplicas == *deploy.Spec.Replicas
	generationMatch := deploy.Status.ObservedGeneration == deploy.GetObjectMeta().GetGeneration()
	return replicaAvailable && replicaUpdated && generationMatch
}

// isDeployReady checks if the deploy is ready
// endpoint should be set to nil if you expect the deployment to be created or updated
func (r *DifyPluginReconciler) isDeployReady(ctx context.Context, plg *plugincrdv1.DifyPlugin) (*runnerEndpoint, error) {
	var ing = &netv1.Ingress{}
	var svc = &corev1.Service{}
	dep, err := r.getDeploy(ctx, plg)
	if err != nil {
		if kerrors.IsNotFound(err) {
			return nil, nil
		}
		if !kerrors.IsAlreadyExists(err) {
			return nil, err
		}
	}

	if !isDeployReady(ctx, dep) {
		pullWaiting, err := r.isImagePullWaiting(ctx, plg, dep)
		if err != nil {
			return nil, err
		}
		return &runnerEndpoint{
			ready:            false,
			waiting:          true,
			imagePullWaiting: pullWaiting,
		}, nil
	}

	svcName := types.NamespacedName{
		Namespace: plg.Namespace,
		Name:      manifest.SvcName(plg.Name),
	}

	var endpoint string
	if plg.Spec.Runner.Name == plugincrdv1.RunnerK8s {
		err = r.Client.Get(ctx, svcName, svc)
		if err != nil {
			if kerrors.IsNotFound(err) {
				return nil, nil
			}

			if !kerrors.IsAlreadyExists(err) {
				return nil, err
			}
		}

		endpoint = fmt.Sprintf("http://%s.%s:%d", svcName.Name, svc.Namespace, manifest.ServicePort)
		if plg.Spec.Runner.K8sPod.Ingress != nil {
			ingressName := types.NamespacedName{
				Namespace: plg.Namespace,
				Name:      manifest.IngressName(plg.Name),
			}

			err = r.Client.Get(ctx, ingressName, ing)
			if err != nil {
				if kerrors.IsNotFound(err) {
					return nil, nil
				}
				if !kerrors.IsAlreadyExists(err) {
					return nil, err
				}
			}

			addr := ing.Spec.Rules[0].Host
			if addr == "" || addr == "*" {
				addr = ing.Status.LoadBalancer.Ingress[0].IP
			}
			endpoint = fmt.Sprintf("%s://%s/%s", "http", addr, plg.Name)
		}
	} else {
		resp := manifest.GetLambdaEndpoint(svcName.Name)
		endpoint = resp.URL
	}
	return &runnerEndpoint{
		ready:    true,
		endpoint: endpoint,
	}, nil
}

var imagePullWaitingReasons = map[string]struct{}{
	"ImagePullBackOff": {},
	"ErrImagePull":     {},
}

// isImagePullWaiting reports whether the plugin container of any pod backing dep is
// stuck unable to pull its externally built image. Only meaningful for skip-build
// plugins: gating on SkipBuild keeps built plugins on their existing states and
// avoids the pod informer (and its RBAC requirement) unless the feature is in use.
func (r *DifyPluginReconciler) isImagePullWaiting(ctx context.Context, plg *plugincrdv1.DifyPlugin, dep *appsv1.Deployment) (bool, error) {
	if !plg.Spec.SkipBuild || dep == nil || dep.Spec.Selector == nil {
		return false, nil
	}
	var pods corev1.PodList
	err := r.Client.List(ctx, &pods, client.InNamespace(plg.Namespace), client.MatchingLabels(dep.Spec.Selector.MatchLabels))
	if err != nil {
		return false, err
	}
	for _, pod := range pods.Items {
		for _, cs := range pod.Status.ContainerStatuses {
			if cs.Name != manifest.DifyPluginContainerName || cs.State.Waiting == nil {
				continue
			}
			if _, ok := imagePullWaitingReasons[cs.State.Waiting.Reason]; ok {
				return true, nil
			}
		}
	}
	return false, nil
}
