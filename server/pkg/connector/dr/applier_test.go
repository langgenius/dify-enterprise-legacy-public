package dr

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	pluginClient "github.com/langgenius/dify-enterprise/pkg/client/clientset/versioned"
	"github.com/langgenius/dify-enterprise/pkg/kube/informers"
	"github.com/langgenius/dify-enterprise/pkg/plugin/dr"
	plugincrd "github.com/langgenius/dify-enterprise/pkg/plugincrd"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	kerr "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	restclient "k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"
)

// ---------------------------------------------------------------------------
// fakeInformer — minimal stub satisfying informers.GenericInformer[*plugincrdv1.DifyPlugin].
// Only Get() is needed by the Applier; all other methods panic if called.
// ---------------------------------------------------------------------------

type fakeInformer struct {
	objects map[string]*plugincrdv1.DifyPlugin // keyed by "namespace/name"
}

var _ informers.GenericInformer[*plugincrdv1.DifyPlugin] = (*fakeInformer)(nil)

func (f *fakeInformer) Get(namespace, name string) (*plugincrdv1.DifyPlugin, error) {
	key := namespace + "/" + name
	obj, ok := f.objects[key]
	if !ok {
		return nil, kerr.NewNotFound(
			schema.GroupResource{Group: "enterprise.dify.ai", Resource: "difyplugins"},
			name,
		)
	}
	return obj, nil
}

func (f *fakeInformer) Start(context.Context, ...informers.StartOption) error {
	panic("not implemented")
}
func (f *fakeInformer) Stop()                     {}
func (f *fakeInformer) GetIndexer() cache.Indexer { panic("not implemented") }
func (f *fakeInformer) AddEventHandler(cache.ResourceEventHandler) (cache.ResourceEventHandlerRegistration, error) {
	panic("not implemented")
}
func (f *fakeInformer) QueryByLabels(map[string]string) ([]*plugincrdv1.DifyPlugin, error) {
	panic("not implemented")
}
func (f *fakeInformer) QueryByAnnotations(map[string]string) ([]*plugincrdv1.DifyPlugin, error) {
	panic("not implemented")
}
func (f *fakeInformer) GetFromClient(context.Context, string, string) (*plugincrdv1.DifyPlugin, error) {
	panic("not implemented")
}
func (f *fakeInformer) List() ([]*plugincrdv1.DifyPlugin, error) {
	result := make([]*plugincrdv1.DifyPlugin, 0, len(f.objects))
	for _, o := range f.objects {
		result = append(result, o)
	}
	return result, nil
}
func (f *fakeInformer) ListByNamespace(ns string) ([]*plugincrdv1.DifyPlugin, error) {
	var result []*plugincrdv1.DifyPlugin
	for key, o := range f.objects {
		// key format: "namespace/name"
		if len(key) > len(ns) && key[:len(ns)] == ns && key[len(ns)] == '/' {
			result = append(result, o)
		}
	}
	return result, nil
}
func (f *fakeInformer) IsStopped() bool { return false }
func (f *fakeInformer) IsStarted() bool { return true }

// ---------------------------------------------------------------------------
// fakeAPIServer — minimal in-memory K8s API server for DifyPlugin resources.
// Handles GET, POST (create), PUT (update), DELETE on the DifyPlugin resource.
// ---------------------------------------------------------------------------

type fakeAPIServer struct {
	mu      sync.Mutex
	objects map[string]*plugincrdv1.DifyPlugin // keyed by "namespace/name"
	rvSeq   int64

	updateCalls atomic.Int32
	failCreate  atomic.Bool // when true, POST returns 500
}

func newFakeAPIServer(objects ...*plugincrdv1.DifyPlugin) *fakeAPIServer {
	s := &fakeAPIServer{
		objects: make(map[string]*plugincrdv1.DifyPlugin),
		rvSeq:   100,
	}
	for _, o := range objects {
		key := o.Namespace + "/" + o.Name
		if o.ResourceVersion == "" {
			o.ResourceVersion = "100"
		}
		s.objects[key] = o.DeepCopy()
	}
	return s
}

func (s *fakeAPIServer) nextRV() string {
	s.rvSeq++
	return strings.Repeat("0", 3) + strings.TrimLeft(strings.Repeat("0", 3), "0")
}

// ServeHTTP handles HTTP requests for the DifyPlugin resource.
// Path format: /apis/enterprise.dify.ai/v1/namespaces/{ns}/difyplugins/{name}
func (s *fakeAPIServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Parse path: /apis/enterprise.dify.ai/v1/namespaces/{ns}/difyplugins[/{name}]
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	// Expected: apis/enterprise.dify.ai/v1/namespaces/{ns}/difyplugins[/{name}]
	// Indices:  0    1                  2  3          4    5            6

	if len(parts) < 6 || parts[5] != "difyplugins" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	ns := parts[4]
	name := ""
	if len(parts) > 6 {
		name = parts[6]
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	switch r.Method {
	case http.MethodGet:
		if name == "" {
			http.Error(w, "list not implemented", http.StatusNotImplemented)
			return
		}
		key := ns + "/" + name
		obj, ok := s.objects[key]
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			status := metav1.Status{
				TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"},
				Status:   "Failure",
				Message:  "difyplugins.enterprise.dify.ai \"" + name + "\" not found",
				Reason:   metav1.StatusReasonNotFound,
				Code:     http.StatusNotFound,
			}
			json.NewEncoder(w).Encode(status)
			return
		}
		obj.TypeMeta = metav1.TypeMeta{Kind: "DifyPlugin", APIVersion: "enterprise.dify.ai/v1"}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(obj)

	case http.MethodPost:
		if s.failCreate.Load() {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(metav1.Status{
				TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"},
				Status:   "Failure",
				Message:  "injected failure",
				Reason:   metav1.StatusReasonInternalError,
				Code:     http.StatusInternalServerError,
			})
			return
		}
		var dp plugincrdv1.DifyPlugin
		if err := json.NewDecoder(r.Body).Decode(&dp); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		key := ns + "/" + dp.Name
		if _, exists := s.objects[key]; exists {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			status := metav1.Status{
				TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"},
				Status:   "Failure",
				Message:  "difyplugins.enterprise.dify.ai \"" + dp.Name + "\" already exists",
				Reason:   metav1.StatusReasonAlreadyExists,
				Code:     http.StatusConflict,
			}
			json.NewEncoder(w).Encode(status)
			return
		}
		s.rvSeq++
		dp.ResourceVersion = strings.Repeat("0", 3)
		dp.Namespace = ns
		s.objects[key] = dp.DeepCopy()
		dp.TypeMeta = metav1.TypeMeta{Kind: "DifyPlugin", APIVersion: "enterprise.dify.ai/v1"}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(&dp)

	case http.MethodPut:
		s.updateCalls.Add(1)
		if name == "" {
			http.Error(w, "name required", http.StatusBadRequest)
			return
		}
		var dp plugincrdv1.DifyPlugin
		if err := json.NewDecoder(r.Body).Decode(&dp); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		key := ns + "/" + name
		if _, exists := s.objects[key]; !exists {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			status := metav1.Status{
				TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"},
				Status:   "Failure",
				Reason:   metav1.StatusReasonNotFound,
				Code:     http.StatusNotFound,
			}
			json.NewEncoder(w).Encode(status)
			return
		}
		s.rvSeq++
		dp.ResourceVersion = strings.Repeat("0", 3)
		dp.Namespace = ns
		dp.Name = name
		s.objects[key] = dp.DeepCopy()
		dp.TypeMeta = metav1.TypeMeta{Kind: "DifyPlugin", APIVersion: "enterprise.dify.ai/v1"}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(&dp)

	case http.MethodDelete:
		if name == "" {
			http.Error(w, "name required", http.StatusBadRequest)
			return
		}
		key := ns + "/" + name
		if _, exists := s.objects[key]; !exists {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			status := metav1.Status{
				TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"},
				Status:   "Failure",
				Reason:   metav1.StatusReasonNotFound,
				Code:     http.StatusNotFound,
			}
			json.NewEncoder(w).Encode(status)
			return
		}
		delete(s.objects, key)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(metav1.Status{Status: "Success"})

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// exists returns true if the named object exists in the fake server's store.
func (s *fakeAPIServer) exists(ns, name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.objects[ns+"/"+name]
	return ok
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func newTestApplier(t *testing.T, objects ...*plugincrdv1.DifyPlugin) (*Applier, *fakeAPIServer) {
	t.Helper()

	api := newFakeAPIServer(objects...)
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)

	cs, err := pluginClient.NewForConfig(&restclient.Config{Host: server.URL})
	require.NoError(t, err)

	inf := &fakeInformer{objects: make(map[string]*plugincrdv1.DifyPlugin)}

	return &Applier{
		conf: &config.Bootstrap{
			Namespace:          "test-ns",
			PluginScheduleInfo: &config.PluginScheduleInfo{},
		},
		namespace: "test-ns",
		dpClient:  cs,
		informer:  inf,
		logger:    slog.Default(),
	}, api
}

// seedInformer adds DifyPlugin objects to the fakeInformer lookup map.
func seedInformer(a *Applier, objs ...*plugincrdv1.DifyPlugin) {
	inf := a.informer.(*fakeInformer)
	for _, o := range objs {
		key := o.Namespace + "/" + o.Name
		inf.objects[key] = o
	}
}

// ---------------------------------------------------------------------------
// TestCrdMatchesDesired — table-driven
// ---------------------------------------------------------------------------

func TestCrdMatchesDesired(t *testing.T) {
	t.Parallel()
	a, _ := newTestApplier(t)

	baseLive := func() *plugincrdv1.DifyPlugin {
		return &plugincrdv1.DifyPlugin{
			ObjectMeta: metav1.ObjectMeta{
				Labels:      map[string]string{"app": "dify", "env": "prod"},
				Annotations: map[string]string{"note": "v1"},
			},
			Spec: plugincrdv1.DifyPluginSpec{
				Runner: plugincrdv1.Runner{K8sPod: plugincrdv1.K8sPod{Image: "img:1"}},
			},
		}
	}

	tests := map[string]struct {
		live    func() *plugincrdv1.DifyPlugin
		desired func() *plugincrdv1.DifyPlugin
		want    bool
	}{
		"spec_match": {
			live: baseLive,
			desired: func() *plugincrdv1.DifyPlugin {
				return baseLive()
			},
			want: true,
		},
		"spec_mismatch": {
			live: baseLive,
			desired: func() *plugincrdv1.DifyPlugin {
				d := baseLive()
				d.Spec.Runner.K8sPod.Image = "img:2"
				return d
			},
			want: false,
		},
		"label_mismatch": {
			live: func() *plugincrdv1.DifyPlugin {
				l := baseLive()
				delete(l.Labels, "app") // missing a desired label
				return l
			},
			desired: baseLive,
			want:    false,
		},
		"annotation_mismatch": {
			live: func() *plugincrdv1.DifyPlugin {
				l := baseLive()
				l.Annotations["note"] = "v2"
				return l
			},
			desired: baseLive,
			want:    false,
		},
		"extra_live_labels_ok": {
			live: func() *plugincrdv1.DifyPlugin {
				l := baseLive()
				l.Labels["extra"] = "yes"
				return l
			},
			desired: baseLive,
			want:    true,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := a.crdMatchesDesired(tc.live(), tc.desired())
			assert.Equal(t, tc.want, got)
		})
	}
}

// ---------------------------------------------------------------------------
// TestDeleteInstanceCRD_Fencing — table-driven
// ---------------------------------------------------------------------------

func TestDeleteInstanceCRD_Fencing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tests := map[string]struct {
		preSeeded   *plugincrdv1.DifyPlugin // nil means nothing in API server
		wantDeleted bool
	}{
		"managed_by_dr": {
			preSeeded: &plugincrdv1.DifyPlugin{
				ObjectMeta: metav1.ObjectMeta{
					Name:        "inst-1",
					Namespace:   "test-ns",
					Annotations: map[string]string{plugincrd.AnnoKeyManagedBy: plugincrd.ManagedByDRReconciler},
				},
			},
			wantDeleted: true,
		},
		"managed_by_other": {
			preSeeded: &plugincrdv1.DifyPlugin{
				ObjectMeta: metav1.ObjectMeta{
					Name:        "inst-1",
					Namespace:   "test-ns",
					Annotations: map[string]string{plugincrd.AnnoKeyManagedBy: "something-else"},
				},
			},
			wantDeleted: true,
		},
		"no_managed_label": {
			preSeeded: &plugincrdv1.DifyPlugin{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "inst-1",
					Namespace: "test-ns",
					Labels:    map[string]string{},
				},
			},
			wantDeleted: true,
		},
		"not_found": {
			preSeeded:   nil,
			wantDeleted: false,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var objects []*plugincrdv1.DifyPlugin
			if tc.preSeeded != nil {
				objects = append(objects, tc.preSeeded)
			}
			a, api := newTestApplier(t, objects...)

			err := a.deleteInstanceCRD(ctx, "inst-1")
			require.NoError(t, err)

			if tc.wantDeleted {
				assert.False(t, api.exists("test-ns", "inst-1"), "CRD should have been deleted")
			} else if tc.preSeeded != nil {
				assert.True(t, api.exists("test-ns", "inst-1"), "CRD should NOT have been deleted")
			}
		})
	}
}

// ---------------------------------------------------------------------------
// TestUpdateExistingCRD_NoOp — verifies skip vs update based on drift
// ---------------------------------------------------------------------------

func TestUpdateExistingCRD_NoOp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	tests := map[string]struct {
		liveImage    string
		desiredImage string
		wantUpdate   bool
	}{
		"noop_skip": {
			liveImage:    "img:1",
			desiredImage: "img:1",
			wantUpdate:   false,
		},
		"drift_update": {
			liveImage:    "img:1",
			desiredImage: "img:2",
			wantUpdate:   true,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			existing := &plugincrdv1.DifyPlugin{
				ObjectMeta: metav1.ObjectMeta{
					Name:        "inst-1",
					Namespace:   "test-ns",
					Labels:      map[string]string{"app": "dify"},
					Annotations: map[string]string{"note": "v1"},
				},
				Spec: plugincrdv1.DifyPluginSpec{
					Runner: plugincrdv1.Runner{K8sPod: plugincrdv1.K8sPod{Image: tc.liveImage}},
				},
			}
			a, api := newTestApplier(t, existing)

			// Reset update counter after setup.
			api.updateCalls.Store(0)

			desired := &plugincrdv1.DifyPlugin{
				ObjectMeta: metav1.ObjectMeta{
					Name:        "inst-1",
					Namespace:   "test-ns",
					Labels:      map[string]string{"app": "dify"},
					Annotations: map[string]string{"note": "v1"},
				},
				Spec: plugincrdv1.DifyPluginSpec{
					Runner: plugincrdv1.Runner{K8sPod: plugincrdv1.K8sPod{Image: tc.desiredImage}},
				},
			}

			err := a.updateExistingCRD(ctx, "inst-1", desired)
			require.NoError(t, err)

			if tc.wantUpdate {
				assert.Greater(t, api.updateCalls.Load(), int32(0), "Update should have been called")
			} else {
				assert.Equal(t, int32(0), api.updateCalls.Load(), "Update should NOT have been called (no-op)")
			}
		})
	}
}

// ---------------------------------------------------------------------------
// TestApplyInstance_ScaleToZeroDefault — only new CRs get the default
// ---------------------------------------------------------------------------

func TestApplyInstance_ScaleToZeroDefault(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	imageRef := "img:2"
	desired := &dr.DesiredState{InstanceName: "plg", PluginID: "plg", PluginUID: "plg-uid", ImageRef: &imageRef}
	stz := &config.ScaleToZero{Enabled: true, IdleSeconds: 90}

	t.Run("create_applies_default", func(t *testing.T) {
		t.Parallel()
		a, _ := newTestApplier(t)
		a.conf.ScaleToZero = stz

		require.NoError(t, a.applyInstance(ctx, desired, nil))

		got, err := a.dpClient.EnterpriseV1().DifyPlugins("test-ns").Get(ctx, "plg", metav1.GetOptions{})
		require.NoError(t, err)
		assert.Equal(t, "true", got.Annotations[plugincrd.AnnoKeyScaleToZeroEnabled])
		assert.Equal(t, "90", got.Annotations[plugincrd.AnnoKeyScaleToZeroIdleSeconds])
	})

	t.Run("update_keeps_own", func(t *testing.T) {
		t.Parallel()
		existing := &plugincrdv1.DifyPlugin{
			ObjectMeta: metav1.ObjectMeta{
				Name:        "plg",
				Namespace:   "test-ns",
				Annotations: map[string]string{plugincrd.AnnoKeyScaleToZeroEnabled: "false"},
			},
		}
		a, _ := newTestApplier(t, existing)
		a.conf.ScaleToZero = stz
		seedInformer(a, existing)

		require.NoError(t, a.applyInstance(ctx, desired, nil))

		got, err := a.dpClient.EnterpriseV1().DifyPlugins("test-ns").Get(ctx, "plg", metav1.GetOptions{})
		require.NoError(t, err)
		assert.Equal(t, "false", got.Annotations[plugincrd.AnnoKeyScaleToZeroEnabled])
		assert.NotContains(t, got.Annotations, plugincrd.AnnoKeyScaleToZeroIdleSeconds)
	})
}

// ---------------------------------------------------------------------------
// TestUpdateExistingCRD_RolloutTime — RolloutTime is cluster-local state
// ---------------------------------------------------------------------------

func TestUpdateExistingCRD_RolloutTime(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pending := metav1.NewTime(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))

	tests := map[string]struct {
		desiredImage   string
		desiredNonce   string
		wantUpdate     bool
		wantNewRollout bool
	}{
		"pending_rollout_is_not_drift": {
			desiredImage: "img:1",
			desiredNonce: "n1",
		},
		"unrelated_drift_keeps_pending_rollout": {
			desiredImage: "img:2",
			desiredNonce: "n1",
			wantUpdate:   true,
		},
		"nonce_change_schedules_new_rollout": {
			desiredImage:   "img:1",
			desiredNonce:   "n2",
			wantUpdate:     true,
			wantNewRollout: true,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			liveRollout := pending
			existing := &plugincrdv1.DifyPlugin{
				ObjectMeta: metav1.ObjectMeta{
					Name:        "inst-1",
					Namespace:   "test-ns",
					Annotations: map[string]string{"enterprise.dify.ai/restart-nonce": "n1"},
				},
				Spec: plugincrdv1.DifyPluginSpec{
					RolloutTime: &liveRollout,
					Runner:      plugincrdv1.Runner{K8sPod: plugincrdv1.K8sPod{Image: "img:1"}},
				},
			}
			a, api := newTestApplier(t, existing)

			desired := &plugincrdv1.DifyPlugin{
				ObjectMeta: metav1.ObjectMeta{
					Name:        "inst-1",
					Namespace:   "test-ns",
					Annotations: map[string]string{"enterprise.dify.ai/restart-nonce": tc.desiredNonce},
				},
				Spec: plugincrdv1.DifyPluginSpec{
					Runner: plugincrdv1.Runner{K8sPod: plugincrdv1.K8sPod{Image: tc.desiredImage}},
				},
			}

			require.NoError(t, a.updateExistingCRD(ctx, "inst-1", desired))

			assert.Equal(t, tc.wantUpdate, api.updateCalls.Load() > 0, "update called")
			got, err := a.dpClient.EnterpriseV1().DifyPlugins("test-ns").Get(ctx, "inst-1", metav1.GetOptions{})
			require.NoError(t, err)
			require.NotNil(t, got.Spec.RolloutTime, "rolloutTime must not be cleared")
			if tc.wantNewRollout {
				assert.True(t, got.Spec.RolloutTime.After(pending.Time), "got %v, want after %v", got.Spec.RolloutTime, pending)
			} else {
				assert.True(t, got.Spec.RolloutTime.Equal(&pending), "got %v, want %v", got.Spec.RolloutTime, pending)
			}
		})
	}
}
