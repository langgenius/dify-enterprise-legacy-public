package controller

import (
	"context"
	"time"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/kube/controllerutils"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd/manifest"
	"sigs.k8s.io/controller-runtime/pkg/log"
)

// return true if rollout is performed
// set status if necessary
func (r *DifyPluginReconciler) rolloutIfRequired(ctx context.Context, plg *plugincrdv1.DifyPlugin) (bool, error) {

	scheduleRollout := plg.Spec.RolloutTime
	lastRollout := plg.Status.LastRolloutTime

	if scheduleRollout == nil || (lastRollout != nil && lastRollout.Equal(scheduleRollout)) {
		return false, nil
	}
	deploy, err := r.ManifestGenerator.GenerateDeployment(
		ctx, plg,
		manifest.WithPodAnnotation(plugincrd.AnnoKeyPodCreatedAt, scheduleRollout.Format(time.RFC3339)),
	)

	if err != nil {
		return false, err
	}
	log.FromContext(ctx).Info("rollout dify plugin", "name", plg.Name, "scheduleRollout", scheduleRollout, "lastRollout", lastRollout)

	if err := controllerutils.Create(ctx, r.Client, plg, deploy, true, true); err != nil {
		return false, err
	}

	plg.Status.LastRolloutTime = scheduleRollout
	plg.Status.State = plugincrdv1.PluginStateUpgrading
	plg.Status.Ready = "false"

	return true, nil
}
