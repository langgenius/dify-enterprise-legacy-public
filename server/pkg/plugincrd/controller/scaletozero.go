package controller

import (
	"context"
	"strconv"
	"time"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd"
	coordinationv1 "k8s.io/api/coordination/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

// minRequeue bounds how soon the controller re-evaluates idleness so a plugin
// whose lease is about to expire is still checked promptly.
const scaleToZeroMinRequeue = 5 * time.Second

// ScaleToZeroReconciler owns the runner replica count for plugins that opt into
// scale-to-zero via annotations. It is the SOLE writer of
// spec.runner.k8sPod.replica for those plugins: it toggles between 0 (idle) and
// the snapshotted wake count based on the activity Lease's renewTime.
//
// The activity signal (Lease renewTime) is written by the connector when the
// plugin daemon calls activate/renew — this reconciler never writes the Lease,
// only reads it. Keeping a single writer per direction avoids the two-controller
// races we would otherwise get from an external autoscaler poking /scale.
//
// The main DifyPluginReconciler still owns everything else and propagates
// spec.runner.k8sPod.replica down to the Deployment via its scaleIfRequired
// path, so this reconciler only has to set the desired replica on the CRD.
type ScaleToZeroReconciler struct {
	client.Client
}

// +kubebuilder:rbac:groups=coordination.k8s.io,resources=leases,verbs=get;list;watch

func (r *ScaleToZeroReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	plg := &plugincrdv1.DifyPlugin{}
	if err := r.Get(ctx, req.NamespacedName, plg); err != nil {
		return reconcile.Result{}, client.IgnoreNotFound(err)
	}

	policy := plugincrd.ParseScaleToZeroPolicy(plg.Annotations)
	if !policy.Enabled {
		// Not opted in — leave the plugin entirely to the main reconciler.
		return reconcile.Result{}, nil
	}

	// Don't interfere until the plugin has been built and has a runner workload
	// to scale; scaling replica on a not-yet-built plugin is meaningless.
	if plg.Spec.Runner.Name != plugincrdv1.RunnerK8s {
		return reconcile.Result{}, nil
	}
	if plg.Status.BuildEndAt == nil && !plg.Spec.SkipBuild {
		return reconcile.Result{}, nil
	}

	// Read the activity lease. Absent lease == never activated == idle.
	lease := &coordinationv1.Lease{}
	leaseKey := types.NamespacedName{Namespace: plg.Namespace, Name: plugincrd.ActivityLeaseName(plg.Name)}
	var lastRenew time.Time
	haveLease := false
	if err := r.Get(ctx, leaseKey, lease); err != nil {
		if !kerrors.IsNotFound(err) {
			return reconcile.Result{}, err
		}
	} else if lease.Spec.RenewTime != nil {
		lastRenew = lease.Spec.RenewTime.Time
		haveLease = true
	}

	idle := !haveLease || time.Since(lastRenew) >= policy.IdleTimeout()
	current := plg.Spec.Runner.K8sPod.Replica

	if idle {
		if current > 0 {
			logger.Info("scale-to-zero: scaling down idle plugin", "name", plg.Name, "from", current)
			if err := r.setReplica(ctx, plg, 0, current); err != nil {
				return reconcile.Result{}, err
			}
		}
		// Nothing to requeue: a renewal of the lease triggers reconcile via the
		// Owns(Lease) watch.
		return reconcile.Result{}, nil
	}

	// Active: ensure the plugin is woken to its snapshotted replica count.
	if current == 0 {
		wake := plugincrd.WakeReplicas(plg.Annotations)
		logger.Info("scale-to-zero: waking plugin", "name", plg.Name, "to", wake)
		if err := r.setReplica(ctx, plg, wake, 0); err != nil {
			return reconcile.Result{}, err
		}
	}

	// Re-check once the current lease would have expired.
	remaining := policy.IdleTimeout() - time.Since(lastRenew)
	if remaining < scaleToZeroMinRequeue {
		remaining = scaleToZeroMinRequeue
	}
	return reconcile.Result{RequeueAfter: remaining}, nil
}

// setReplica patches the runner replica count on the CRD. When scaling down to
// zero it first snapshots the outgoing replica count into an annotation so the
// subsequent wake restores it. Uses a merge patch so only the replica field and
// the snapshot annotation change.
func (r *ScaleToZeroReconciler) setReplica(ctx context.Context, plg *plugincrdv1.DifyPlugin, target, snapshot int) error {
	patch := client.MergeFrom(plg.DeepCopy())
	plg.Spec.Runner.K8sPod.Replica = target
	if target == 0 && snapshot > 0 {
		if plg.Annotations == nil {
			plg.Annotations = map[string]string{}
		}
		plg.Annotations[plugincrd.AnnoKeyScaleToZeroWakeReplicas] = strconv.Itoa(snapshot)
	}
	return r.Patch(ctx, plg, patch)
}

// SetupWithManager registers the reconciler, watching DifyPlugins and the
// activity Leases they own (the connector sets an ownerReference to the plugin
// on the lease, so a create/renew enqueues the owning plugin).
//
// builder.MatchEveryOwner is required: the connector sets the plugin as a plain
// (non-controller) owner of the lease, but Owns() defaults to only enqueuing for
// controller owner references. Without it, lease renewals would never trigger a
// reconcile and a scaled-to-zero plugin would never wake.
func (r *ScaleToZeroReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&plugincrdv1.DifyPlugin{}).
		Owns(&coordinationv1.Lease{}, builder.MatchEveryOwner).
		Named("difyplugin-scaletozero").
		Complete(r)
}
