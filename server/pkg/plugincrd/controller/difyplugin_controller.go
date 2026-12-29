/*
Copyright 2025.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd/manifest"
)

// DifyPluginReconciler reconciles a DifyPlugin object
type DifyPluginReconciler struct {
	client.Client
	Scheme            *runtime.Scheme
	RunnerImages      map[string]string
	BuilderImages     map[string]string
	ManifestGenerator manifest.ManifestGenerator
}

func (r *DifyPluginReconciler) getDeploy(ctx context.Context, plg *plugincrdv1.DifyPlugin) (*appsv1.Deployment, error) {
	var dep = &appsv1.Deployment{}
	deployName := types.NamespacedName{
		Namespace: plg.Namespace,
		Name:      plg.Name,
	}
	err := r.Client.Get(ctx, deployName, dep)
	if err != nil {
		return nil, err
	}
	return dep, nil
}

func (r *DifyPluginReconciler) finalizeStatus(ctx context.Context, res *runnerEndpoint, plg *plugincrdv1.DifyPlugin) (reconcile.Result, error) {
	var err error
	if res.ready {
		plg.Status.State = plugincrdv1.PluginStateRunning
		plg.Status.Endpoint = res.endpoint
		plg.Status.Ready = "true"
		plg.Status.Message = ""
	}
	if res.waiting {
		if res.imagePullWaiting {
			plg.Status.State = plugincrdv1.PluginStateWaitingImage
			plg.Status.Message = fmt.Sprintf("waiting for image %s", plg.Spec.Runner.K8sPod.Image)
		} else {
			if plg.Status.State == plugincrdv1.PluginStateWaitingImage {
				// image became pullable but pods still not ready (e.g. crash loop):
				// WaitingImage would now mislead - fall back to the generic not-ready state
				plg.Status.State = plugincrdv1.PluginStateUnhealthy
			}
			plg.Status.Message = ""
		}
		err = r.Status().Update(ctx, plg)
		if err != nil {
			return reconcile.Result{}, err
		}
		return reconcile.Result{
			RequeueAfter: time.Second * 10,
		}, nil
	}
	err = r.Status().Update(ctx, plg)
	if err != nil {
		return reconcile.Result{}, err
	}
	return reconcile.Result{}, nil
}

// failInvalidSpec records a spec the controller cannot apply and stops
// requeueing: the same spec fails again, and a spec change triggers reconcile.
func (r *DifyPluginReconciler) failInvalidSpec(ctx context.Context, plg *plugincrdv1.DifyPlugin, err error) (reconcile.Result, error) {
	log.FromContext(ctx).Error(err, "invalid dify plugin spec", "name", plg.Name)
	plg.Status.State = plugincrdv1.PluginStateError
	plg.Status.Message = err.Error()
	return reconcile.Result{}, r.Status().Update(ctx, plg)
}

// +kubebuilder:rbac:groups=enterprise.dify.ai,resources=difyplugins,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=enterprise.dify.ai,resources=difyplugins/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=enterprise.dify.ai,resources=difyplugins/scale,verbs=get;update;patch
// +kubebuilder:rbac:groups=enterprise.dify.ai,resources=difyplugins/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
// TODO(user): Modify the Reconcile function to compare the state specified by
// the DifyPlugin object against the actual cluster state, and then
// perform operations to make the cluster state reflect the state specified by
// the user.
//
// For more details, check Reconcile and its Result here:
// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.20.2/pkg/reconcile
func (r *DifyPluginReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	_ = log.FromContext(ctx)

	var plg = &plugincrdv1.DifyPlugin{}

	err := r.Client.Get(ctx, req.NamespacedName, plg)
	if err != nil {
		return reconcile.Result{}, client.IgnoreNotFound(err)
	}

	if !plg.Spec.SkipBuild {
		if plg.Status.BuildEndAt == nil {
			return r.checkAndBuild(ctx, plg)
		}

		if plg.Status.State == plugincrdv1.PluginStateBuildFailed {
			return reconcile.Result{}, nil
		}
	}

	// sync scale status
	err = syncScaleStatus(ctx, r.Client, plg)
	if err != nil {
		return reconcile.Result{}, err
	}

	res, err := r.isDeployReady(ctx, plg)
	if err != nil {
		return reconcile.Result{}, err
	}

	// configure the runner regardless of the deploy ready status
	// configure does not trigger restarts or endpoint changes
	// changes take effect after restart
	err = r.configure(ctx, plg)
	if err != nil {
		return reconcile.Result{}, err
	}
	if res != nil {
		// already deployed
		// perform any update if required.
		rollouted, err := r.rolloutIfRequired(ctx, plg)
		if errors.Is(err, manifest.ErrInvalidInjection) {
			return r.failInvalidSpec(ctx, plg, err)
		}
		if err != nil {
			return reconcile.Result{}, err
		}
		scaled, err := r.scaleIfRequired(ctx, plg)
		if err != nil {
			return reconcile.Result{}, err
		}

		if !(rollouted || scaled) {
			return r.finalizeStatus(ctx, res, plg)
		} else {
			return reconcile.Result{}, r.Status().Update(ctx, plg)
		}
	} else {
		plg.Status.State = plugincrdv1.PluginStateUnhealthy
		plg.Status.Message = ""
		err = r.run(ctx, plg)
		if errors.Is(err, manifest.ErrInvalidInjection) {
			return r.failInvalidSpec(ctx, plg, err)
		}
		if err != nil {
			return reconcile.Result{}, err
		}
		err = r.Status().Update(ctx, plg)
		if err != nil {
			return reconcile.Result{}, err
		}
		return reconcile.Result{
			RequeueAfter: time.Second * 10,
		}, nil
	}
}

// SetupWithManager sets up the controller with the Manager.
func (r *DifyPluginReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&plugincrdv1.DifyPlugin{}).
		Owns(&appsv1.Deployment{}).
		Owns(&corev1.Service{}).
		Owns(&netv1.Ingress{}).
		Owns(&corev1.ConfigMap{}).
		Owns(&batchv1.Job{}).
		Named("difyplugin").
		Complete(r)
}
