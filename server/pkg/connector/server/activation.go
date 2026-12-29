package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd"
	coordinationv1 "k8s.io/api/coordination/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

const (
	// activateReadyTimeout bounds how long activate waits for a woken plugin to
	// become ready. It is a backstop; the plugin daemon sets its own deadline.
	activateReadyTimeout = 60 * time.Second

	// activateCheckPeriod is how often the readiness watcher re-checks a waking
	// plugin. It is much shorter than the launch-phase default so cold starts are
	// detected quickly; each check is a cheap informer-cache read.
	activateCheckPeriod = 1 * time.Second

	// difyPluginAPIVersion / difyPluginKind identify the DifyPlugin owner set on
	// the activity Lease so it is garbage-collected with the plugin.
	difyPluginAPIVersion = "enterprise.dify.ai/v1"
	difyPluginKind       = "DifyPlugin"
	leaseHolderIdentity  = "plugin-connector"
)

type activationRequest struct {
	InstanceID string `json:"instance_id"`
}

type activationResponse struct {
	Ready    bool   `json:"ready"`
	Endpoint string `json:"endpoint,omitempty"`
}

// activateHandler renews the activity lease for a plugin (waking it if scaled to
// zero) and blocks until the plugin is ready, so the daemon can safely dispatch
// the invocation afterwards. The same endpoint doubles as the periodic renew the
// daemon calls while a plugin is actively serving — lease writes are throttled so
// a burst of calls against a still-fresh lease does not hammer the API server.
func activateHandler(conf *config.Bootstrap) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req activationRequest
		if err := c.ShouldBindJSON(&req); err != nil || req.InstanceID == "" {
			c.JSON(400, gin.H{"error": "instance_id is required"})
			return
		}
		ctx := c.Request.Context()
		dp, err := getPluginCached(ctx, conf.Namespace, req.InstanceID)
		if err != nil {
			if apierrors.IsNotFound(err) {
				c.JSON(404, gin.H{"error": "plugin instance not found"})
				return
			}
			slog.ErrorContext(ctx, "activate: failed to get plugin", "instance", req.InstanceID, "error", err)
			c.JSON(500, gin.H{"error": err.Error()})
			return
		}
		// Strictly opt-in: a plugin that has not enabled scale-to-zero is always
		// running, so activate is a no-op — no lease is created/renewed and we
		// don't wait. This keeps zero blast radius (no lease writes, no lease
		// RBAC, no readiness wait) for non-enabled plugins.
		policy := plugincrd.ParseScaleToZeroPolicy(dp.Annotations)
		if !policy.Enabled {
			c.JSON(200, activationResponse{Ready: true, Endpoint: dp.Status.Endpoint})
			return
		}
		if err := renewActivityLease(ctx, conf.Namespace, dp, policy.IdleTimeout()); err != nil {
			slog.ErrorContext(ctx, "activate: failed to renew lease", "instance", req.InstanceID, "error", err)
			c.JSON(500, gin.H{"error": err.Error()})
			return
		}
		endpoint, ready := waitPluginReady(ctx, conf.Namespace, req.InstanceID)
		if !ready {
			c.JSON(504, activationResponse{Ready: false})
			return
		}
		c.JSON(200, activationResponse{Ready: true, Endpoint: endpoint})
	}
}

// getPluginCached reads the plugin from the shared informer cache, falling back
// to the API server only when the cache misses (e.g. just created), to avoid an
// API read on every activate call.
func getPluginCached(ctx context.Context, namespace, name string) (*plugincrdv1.DifyPlugin, error) {
	dp, err := plugincrdInformer.Get(namespace, name)
	if err == nil {
		return dp, nil
	}
	if apierrors.IsNotFound(err) {
		return plugincrdInformer.GetFromClient(ctx, namespace, name)
	}
	return nil, err
}

// renewActivityLease sets the lease renewTime to now, creating the lease (owned
// by the plugin, for GC) on first activation. Writes are throttled: while the
// lease is still within the first half of its idle window it is left untouched,
// so frequent activate calls against a warm plugin do not write to the API
// server. When a plugin is scaled to zero its lease is already stale, so the
// wake-up call always renews.
func renewActivityLease(ctx context.Context, namespace string, dp *plugincrdv1.DifyPlugin, idleTimeout time.Duration) error {
	leases := kubeClient.CoordinationV1().Leases(namespace)
	name := plugincrd.ActivityLeaseName(dp.Name)
	now := metav1.NowMicro()

	lease, err := leases.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		holder := leaseHolderIdentity
		created := &coordinationv1.Lease{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: namespace,
				Labels:    map[string]string{plugincrd.LabelKeyPluginInstanceName: dp.Name},
				OwnerReferences: []metav1.OwnerReference{{
					APIVersion: difyPluginAPIVersion,
					Kind:       difyPluginKind,
					Name:       dp.Name,
					UID:        dp.UID,
				}},
			},
			Spec: coordinationv1.LeaseSpec{
				HolderIdentity: &holder,
				AcquireTime:    &now,
				RenewTime:      &now,
			},
		}
		if _, err := leases.Create(ctx, created, metav1.CreateOptions{}); err != nil {
			if apierrors.IsAlreadyExists(err) {
				return renewActivityLease(ctx, namespace, dp, idleTimeout)
			}
			return err
		}
		return nil
	}
	if err != nil {
		return err
	}
	// Throttle: skip the write while the lease is still comfortably fresh.
	if lease.Spec.RenewTime != nil && time.Since(lease.Spec.RenewTime.Time) < idleTimeout/2 {
		return nil
	}
	patch, err := json.Marshal(map[string]any{
		"spec": map[string]any{"renewTime": now},
	})
	if err != nil {
		return err
	}
	_, err = leases.Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{})
	return err
}

// activateWatchState tracks the outcome of a single activate readiness wait.
type activateWatchState struct {
	done     chan struct{}
	ready    bool
	endpoint string
	once     sync.Once
}

func (s *activateWatchState) finish(ready bool, endpoint string) {
	s.once.Do(func() {
		s.ready = ready
		s.endpoint = endpoint
		close(s.done)
	})
}

func (s *activateWatchState) terminated() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

// waitPluginReady blocks until the plugin reports Running with at least one
// replica, reusing the launch-phase informer-backed watcher rather than polling
// the API server. A plugin scaled to zero reports Running with zero replicas, so
// readiness additionally requires Replicas > 0.
func waitPluginReady(ctx context.Context, namespace, instanceID string) (endpoint string, ready bool) {
	state := &activateWatchState{done: make(chan struct{})}
	pluginWatcher.Watch(&plugincrd.Observation{
		Name:        instanceID,
		Namespace:   namespace,
		ExpireAt:    time.Now().Add(activateReadyTimeout),
		CheckPeriod: activateCheckPeriod,
		Terminated: func() bool {
			return state.terminated()
		},
		OnRunningSuccess: func(dpn *plugincrdv1.DifyPlugin) {
			if dpn.Status.Replicas > 0 {
				state.finish(true, dpn.Status.Endpoint)
			}
		},
		OnTimeout: func() {
			state.finish(false, "")
		},
		OnError: func(error) {
			state.finish(false, "")
		},
	})

	select {
	case <-state.done:
	case <-ctx.Done():
		// Mark terminated so the watcher drops the observation.
		state.finish(false, "")
	}
	return state.endpoint, state.ready
}
