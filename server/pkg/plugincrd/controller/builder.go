package controller

import (
	"context"
	"time"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	batchv1 "k8s.io/api/batch/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

func (r *DifyPluginReconciler) build(ctx context.Context, plg *plugincrdv1.DifyPlugin) error {

	var waitingForCreate = []client.Object{}

	job, err := r.ManifestGenerator.GenerateJob(ctx, plg)
	if err != nil {
		return err
	}
	waitingForCreate = append(waitingForCreate, job)

	cm, err := r.ManifestGenerator.GenerateBuilderConfigMap(ctx, plg)
	if err != nil {
		return err
	}

	waitingForCreate = append(waitingForCreate, cm)

	for _, v := range waitingForCreate {
		err = ctrl.SetControllerReference(plg, v, r.Scheme)
		if err != nil {
			return err
		}
		err = r.Create(ctx, v)
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *DifyPluginReconciler) jobStatus(ctx context.Context, name types.NamespacedName) (string, error) {
	var job = &batchv1.Job{}
	err := r.Client.Get(ctx, name, job)
	if err != nil {
		return "", err
	}
	if job.Status.CompletionTime != nil {
		return "completed", nil
	}
	if job.Status.Failed > *job.Spec.BackoffLimit {
		return "failed", nil
	}
	return "", nil
}

func (r *DifyPluginReconciler) checkAndBuild(ctx context.Context, plg *plugincrdv1.DifyPlugin) (ctrl.Result, error) {
	jobSts, err := r.jobStatus(ctx, types.NamespacedName{
		Namespace: plg.Namespace,
		Name:      plg.Name,
	})
	if kerrors.IsNotFound(err) {
		err = r.build(ctx, plg)
		if err != nil {
			return reconcile.Result{}, err
		}
		plg.Status.State = plugincrdv1.PluginStateBuilding
		err = r.Status().Update(ctx, plg)
		if err != nil {
			return reconcile.Result{}, err
		}
	}
	if err != nil {
		return reconcile.Result{}, err
	}

	now := metav1.Now()
	switch jobSts {
	case "":
		return reconcile.Result{
			Requeue:      true,
			RequeueAfter: 5 * time.Second,
		}, nil
	case "completed":
		plg.Status.State = plugincrdv1.PluginStateBuildCompleted
		plg.Status.BuildEndAt = &now

	case "failed":
		plg.Status.State = plugincrdv1.PluginStateBuildFailed
		plg.Status.BuildEndAt = &now
	}
	err = r.Status().Update(ctx, plg)
	if err != nil {
		return reconcile.Result{}, err
	}
	return reconcile.Result{}, nil
}
