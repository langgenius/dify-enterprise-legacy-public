package dr

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	pluginClient "github.com/langgenius/dify-enterprise/pkg/client/clientset/versioned"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/plugin/dr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"google.golang.org/protobuf/types/known/durationpb"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	restclient "k8s.io/client-go/rest"
)

var (
	_ dr.DesiredStateRepo  = &stubStateRepo{}
	_ dr.DesiredConfigRepo = &stubConfigRepo{}
	_ dr.InstanceSeqRepo   = &stubSeqRepo{}
)

func TestNewReconcilerOptions_ClampsLowValues(t *testing.T) {
	t.Parallel()

	conf := &config.Bootstrap{
		PluginDr: &config.PluginDR{
			ReconcileInterval:     durationpb.New(0),
			ReconcileBatchSize:    -1,
			FullReconcileInterval: durationpb.New(0),
			GcInterval:            durationpb.New(-time.Second),
			DeadLetterThreshold:   0,
			SoftDeleteRetention:   durationpb.New(0),
		},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	opts := newReconcilerOptions(conf, logger)

	assert.Equal(t, time.Second, opts.interval)
	assert.Equal(t, defaultBatchSize, opts.batchSize)
	assert.Equal(t, time.Second, opts.gcInterval)
	assert.Equal(t, time.Second, opts.fullReconcileInterval)
	assert.Equal(t, defaultDeadLetterThreshold, opts.deadLetterThreshold)
	assert.Equal(t, time.Second, opts.softDeleteRetention)
}

func TestNewReconcilerOptions_AppliesConfiguredValues(t *testing.T) {
	t.Parallel()

	conf := &config.Bootstrap{
		PluginDr: &config.PluginDR{
			ReconcileInterval:     durationpb.New(7 * time.Second),
			ReconcileBatchSize:    123,
			FullReconcileInterval: durationpb.New(45 * time.Minute),
			GcInterval:            durationpb.New(7 * time.Minute),
			DeadLetterThreshold:   9,
			SoftDeleteRetention:   durationpb.New(48 * time.Hour),
		},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	opts := newReconcilerOptions(conf, logger)

	assert.Equal(t, 7*time.Second, opts.interval)
	assert.Equal(t, 123, opts.batchSize)
	assert.Equal(t, 45*time.Minute, opts.fullReconcileInterval)
	assert.Equal(t, 7*time.Minute, opts.gcInterval)
	assert.Equal(t, 9, opts.deadLetterThreshold)
	assert.Equal(t, 48*time.Hour, opts.softDeleteRetention)
}

// ---------------------------------------------------------------------------
// Repo stubs — map-based, only implement methods called by code under test.
// ---------------------------------------------------------------------------

// stubStateRepo implements dr.DesiredStateRepo.
type stubStateRepo struct {
	states      map[string]*dr.DesiredState // keyed by instance name
	liveStates  map[string]*dr.DesiredState // GetLive returns from here
	changes     []dr.DesiredStateSummary
	deletedRows []dr.DesiredStateSummary // returned by ListDeletedOlderThan

	listRecentChangesCalls atomic.Int32

	mu            sync.Mutex
	hardDeleted   []string // tracks HardDelete calls
	backfillCalls []string // tracks BackfillUpsert calls (instance names)
}

// AttachTx implements dr.DesiredStateRepo.
func (s *stubStateRepo) AttachTx(tx data.Transaction) (data.AttachableTransactionalRepository[dr.DesiredStateRepo], error) {
	panic("unimplemented")
}

// Begin implements dr.DesiredStateRepo.
func (s *stubStateRepo) Begin(ctx context.Context) (data.TransactionalRepository[dr.DesiredStateRepo], error) {
	panic("unimplemented")
}

// GetTx implements dr.DesiredStateRepo.
func (s *stubStateRepo) GetTx() data.Transaction {
	panic("unimplemented")
}

// Unwrap implements dr.DesiredStateRepo.
func (s *stubStateRepo) Unwrap() dr.DesiredStateRepo {
	panic("unimplemented")
}

func (s *stubStateRepo) Insert(context.Context, dr.InsertStateInput) error { return nil }
func (s *stubStateRepo) BackfillUpsert(_ context.Context, input dr.InsertStateInput, imageRef *string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.backfillCalls = append(s.backfillCalls, input.InstanceName)
	return nil
}
func (s *stubStateRepo) Get(_ context.Context, instanceName string) (*dr.DesiredState, error) {
	return s.states[instanceName], nil
}
func (s *stubStateRepo) GetLive(_ context.Context, instanceName string) (*dr.DesiredState, error) {
	return s.liveStates[instanceName], nil
}
func (s *stubStateRepo) SetImageRef(context.Context, string, string) error { return nil }
func (s *stubStateRepo) TouchRestart(context.Context, string) error        { return nil }
func (s *stubStateRepo) SoftDelete(context.Context, string) error          { return nil }
func (s *stubStateRepo) SoftDeleteByPluginUID(context.Context, string) (int, error) {
	return 0, nil
}
func (s *stubStateRepo) Revive(context.Context, string) error { return nil }
func (s *stubStateRepo) ListRecentChanges(_ context.Context, _ time.Time, _ string, _ int) ([]dr.DesiredStateSummary, error) {
	s.listRecentChangesCalls.Add(1)
	return s.changes, nil
}
func (s *stubStateRepo) ListPendingChanges(_ context.Context, _ string, _ time.Time, _ string, _ int) ([]dr.DesiredStateSummary, error) {
	s.listRecentChangesCalls.Add(1)
	return s.changes, nil
}
func (s *stubStateRepo) ListDeletedOlderThan(_ context.Context, _ time.Time, afterTS *time.Time, afterID string, _ int) ([]dr.DesiredStateSummary, error) {
	// Simulate cursor-based filtering for tests.
	if afterTS == nil {
		return s.deletedRows, nil
	}
	var result []dr.DesiredStateSummary
	for _, row := range s.deletedRows {
		if row.DeletedAt == nil {
			continue
		}
		if row.DeletedAt.After(*afterTS) || (row.DeletedAt.Equal(*afterTS) && row.InstanceName > afterID) {
			result = append(result, row)
		}
	}
	return result, nil
}
func (s *stubStateRepo) DeleteOrphanPending(context.Context, time.Time) (int, error) {
	return 0, nil
}
func (s *stubStateRepo) HardDelete(_ context.Context, instanceName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hardDeleted = append(s.hardDeleted, instanceName)
	return nil
}
func (s *stubStateRepo) BackfillUpsertBatch(_ context.Context, inputs []dr.BackfillStateInput) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, in := range inputs {
		s.backfillCalls = append(s.backfillCalls, in.InstanceName)
	}
	return 0, nil
}

// stubConfigRepo implements dr.DesiredConfigRepo.
type stubConfigRepo struct {
	configs             map[string]*dr.DesiredConfig
	recent              []dr.DesiredConfigSummary
	mu                  sync.Mutex
	createIfAbsentCalls []string // tracks CreateIfAbsent calls (instance names)
}

// AttachTx implements dr.DesiredConfigRepo.
func (s *stubConfigRepo) AttachTx(tx data.Transaction) (data.AttachableTransactionalRepository[dr.DesiredConfigRepo], error) {
	panic("unimplemented")
}

// Begin implements dr.DesiredConfigRepo.
func (s *stubConfigRepo) Begin(ctx context.Context) (data.TransactionalRepository[dr.DesiredConfigRepo], error) {
	panic("unimplemented")
}

// GetTx implements dr.DesiredConfigRepo.
func (s *stubConfigRepo) GetTx() data.Transaction {
	panic("unimplemented")
}

// Unwrap implements dr.DesiredConfigRepo.
func (s *stubConfigRepo) Unwrap() dr.DesiredConfigRepo {
	panic("unimplemented")
}

func (s *stubConfigRepo) Create(context.Context, string, string) error { return nil }
func (s *stubConfigRepo) CreateIfAbsent(_ context.Context, instanceName, _ string, _ string, _ string, _ int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.createIfAbsentCalls = append(s.createIfAbsentCalls, instanceName)
	return nil
}
func (s *stubConfigRepo) Get(_ context.Context, instanceName string) (*dr.DesiredConfig, error) {
	return s.configs[instanceName], nil
}
func (s *stubConfigRepo) CASUpdate(context.Context, string, int64, string, string, int) error {
	return nil
}
func (s *stubConfigRepo) SoftDelete(context.Context, string) error { return nil }
func (s *stubConfigRepo) SoftDeleteByPluginUID(context.Context, string) (int, error) {
	return 0, nil
}
func (s *stubConfigRepo) HardDelete(context.Context, string) error { return nil }
func (s *stubConfigRepo) CreateIfAbsentBatch(_ context.Context, inputs []dr.ConfigBatchInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, in := range inputs {
		s.createIfAbsentCalls = append(s.createIfAbsentCalls, in.InstanceName)
	}
	return nil
}
func (s *stubConfigRepo) ListRecentUpdated(_ context.Context, _ time.Time, _ string, _ int) ([]dr.DesiredConfigSummary, error) {
	return s.recent, nil
}

// stubObservedRepo implements dr.ClusterObservedRepo.
type stubObservedRepo struct {
	mu       sync.Mutex
	observed map[string]*dr.ClusterObserved // keyed by "clusterID/instanceName"
	deleted  []string                       // tracks DeleteByClusterAndInstance calls

	getCalls atomic.Int32
}

func (s *stubObservedRepo) key(clusterID, instanceName string) string {
	return clusterID + "/" + instanceName
}
func (s *stubObservedRepo) Get(_ context.Context, clusterID, instanceName string) (*dr.ClusterObserved, error) {
	s.getCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.observed[s.key(clusterID, instanceName)], nil
}
func (s *stubObservedRepo) Upsert(_ context.Context, u dr.ClusterObservedUpsert) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.observed == nil {
		s.observed = make(map[string]*dr.ClusterObserved)
	}
	s.observed[s.key(u.ClusterID, u.InstanceName)] = &dr.ClusterObserved{
		ClusterID:              u.ClusterID,
		InstanceName:           u.InstanceName,
		ObservedGeneration:     u.ObservedGeneration,
		ObservedConfigVer:      u.ObservedConfigVer,
		LastAttemptedGeneration: u.LastAttemptedGeneration,
		LastStatus:             u.LastStatus,
		AttemptCount:           u.AttemptCount,
	}
	return nil
}
func (s *stubObservedRepo) AllClustersApplied(context.Context, string, int64, time.Duration) (bool, error) {
	return false, nil
}
func (s *stubObservedRepo) CountByInstance(_ context.Context, instanceName string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	suffix := "/" + instanceName
	count := 0
	for k := range s.observed {
		if strings.HasSuffix(k, suffix) {
			count++
		}
	}
	return count, nil
}
func (s *stubObservedRepo) DeleteByInstance(context.Context, string) (int, error) { return 0, nil }
func (s *stubObservedRepo) DeleteByCluster(context.Context, string) (int, error)  { return 0, nil }
func (s *stubObservedRepo) DeleteByClusterAndInstance(_ context.Context, clusterID, instanceName string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleted = append(s.deleted, s.key(clusterID, instanceName))
	delete(s.observed, s.key(clusterID, instanceName))
	return 1, nil
}

// stubHeartbeatRepo implements dr.ClusterHeartbeatRepo.
type stubHeartbeatRepo struct {
	acquireResult      bool
	activeClusters     []dr.ClusterHeartbeat
	bootstrapped       bool
	markedBootstrapped bool
	backfillCRC        uint32
	updatedCRC         uint32
	metaUpdated        bool
}

func (s *stubHeartbeatRepo) Upsert(context.Context, string) error { return nil }
func (s *stubHeartbeatRepo) TryAcquireLease(context.Context, string, string, time.Duration) (bool, error) {
	return s.acquireResult, nil
}
func (s *stubHeartbeatRepo) ListActive(context.Context, time.Duration) ([]dr.ClusterHeartbeat, error) {
	return s.activeClusters, nil
}
func (s *stubHeartbeatRepo) Decommission(context.Context, string) error { return nil }
func (s *stubHeartbeatRepo) IsBootstrapped(context.Context, string) (bool, error) {
	return s.bootstrapped, nil
}
func (s *stubHeartbeatRepo) MarkBootstrapped(context.Context, string) error {
	s.markedBootstrapped = true
	return nil
}
func (s *stubHeartbeatRepo) GetBackfillCRC(_ context.Context, _ string) (uint32, error) {
	return s.backfillCRC, nil
}
func (s *stubHeartbeatRepo) UpdateBackfillMeta(_ context.Context, _ string, crc uint32) error {
	s.updatedCRC = crc
	s.metaUpdated = true
	s.markedBootstrapped = true
	return nil
}

// stubSeqRepo implements dr.InstanceSeqRepo.
type stubSeqRepo struct {
	mu   sync.Mutex
	seqs map[string]int64
}

// AttachTx implements dr.InstanceSeqRepo.
func (s *stubSeqRepo) AttachTx(tx data.Transaction) (data.AttachableTransactionalRepository[dr.InstanceSeqRepo], error) {
	panic("unimplemented")
}

// Begin implements dr.InstanceSeqRepo.
func (s *stubSeqRepo) Begin(ctx context.Context) (data.TransactionalRepository[dr.InstanceSeqRepo], error) {
	panic("unimplemented")
}

// GetTx implements dr.InstanceSeqRepo.
func (s *stubSeqRepo) GetTx() data.Transaction {
	panic("unimplemented")
}

// Unwrap implements dr.InstanceSeqRepo.
func (s *stubSeqRepo) Unwrap() dr.InstanceSeqRepo {
	panic("unimplemented")
}

func (s *stubSeqRepo) AllocateInstanceName(_ context.Context, pluginID string) (string, int64, error) {
	return pluginID, 1, nil
}

func (s *stubSeqRepo) BackfillEnsureMinSeq(_ context.Context, seqs map[string]int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seqs == nil {
		s.seqs = make(map[string]int64)
	}
	for k, v := range seqs {
		if v > s.seqs[k] {
			s.seqs[k] = v
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func newTestReconciler(t *testing.T, opts ...func(*Reconciler)) (*Reconciler, *fakeAPIServer) {
	t.Helper()

	api := newFakeAPIServer()
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)

	cs, err := pluginClient.NewForConfig(&restclient.Config{Host: server.URL})
	require.NoError(t, err)

	inf := &fakeInformer{objects: make(map[string]*plugincrdv1.DifyPlugin)}

	stateRepo := &stubStateRepo{
		states:     make(map[string]*dr.DesiredState),
		liveStates: make(map[string]*dr.DesiredState),
	}
	configRepo := &stubConfigRepo{
		configs: make(map[string]*dr.DesiredConfig),
	}
	observedRepo := &stubObservedRepo{
		observed: make(map[string]*dr.ClusterObserved),
	}
	heartbeatRepo := &stubHeartbeatRepo{acquireResult: true}
	seqRepo := &stubSeqRepo{}

	logger := slog.Default()
	confVal := &config.Bootstrap{
		Namespace:          "test-ns",
		PluginScheduleInfo: &config.PluginScheduleInfo{},
	}

	r := &Reconciler{
		conf:          confVal,
		clusterID:     "cluster-1",
		namespace:     "test-ns",
		dpClient:      cs,
		informer:      inf,
		stateRepo:     stateRepo,
		configRepo:    configRepo,
		observedRepo:  observedRepo,
		heartbeatRepo: heartbeatRepo,
		seqRepo:       seqRepo,
		applier: &Applier{
			conf:      confVal,
			namespace: "test-ns",
			dpClient:  cs,
			informer:  inf,
			logger:    logger,
		},
		logger:                logger,
		interval:              50 * time.Millisecond,
		batchSize:             defaultBatchSize,
		holderID:              "cluster-1-test",
		leaseDuration:         defaultLeaseDuration,
		gcInterval:            defaultGCInterval,
		fullReconcileInterval: defaultFullReconcileInterval,
		deadLetterThreshold:   defaultDeadLetterThreshold,
		softDeleteRetention:   defaultSoftDeleteRetention,
		orphanPendingCutoff:   defaultOrphanPendingCutoff,
	}

	for _, fn := range opts {
		fn(r)
	}
	return r, api
}

// listInformerCRs is a test helper that calls ListByNamespace on a fakeInformer.
func listInformerCRs(t *testing.T, inf *fakeInformer, ns string) []*plugincrdv1.DifyPlugin {
	t.Helper()
	crs, err := inf.ListByNamespace(ns)
	require.NoError(t, err)
	return crs
}

// ---------------------------------------------------------------------------
// TestDeleteInstance_Fencing
// ---------------------------------------------------------------------------

func TestDeleteInstance_Fencing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	now := time.Now()

	tests := map[string]struct {
		getLiveReturn *dr.DesiredState
		wantCRDDelete bool
	}{
		"revived": {
			getLiveReturn: &dr.DesiredState{
				InstanceName: "inst-1",
				DeletedAt:    nil, // not deleted — revived
			},
			wantCRDDelete: false,
		},
		"soft_deleted": {
			getLiveReturn: &dr.DesiredState{
				InstanceName: "inst-1",
				DeletedAt:    &now,
			},
			wantCRDDelete: true,
		},
		"hard_deleted": {
			getLiveReturn: nil, // row gone
			wantCRDDelete: true,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r, _ := newTestReconciler(t)

			stateRepo := r.stateRepo.(*stubStateRepo)
			stateRepo.liveStates["inst-1"] = tc.getLiveReturn

			observedRepo := r.observedRepo.(*stubObservedRepo)
			observedRepo.observed["cluster-1/inst-1"] = &dr.ClusterObserved{
				ClusterID:    "cluster-1",
				InstanceName: "inst-1",
			}

			// Pre-seed a CRD in the API server so deleteInstanceCRD has something to check.
			if tc.wantCRDDelete {
				crd := &plugincrdv1.DifyPlugin{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "inst-1",
						Namespace: "test-ns",
						Labels: map[string]string{
							"enterprise.dify.ai/managed-by": "dr-reconciler",
						},
					},
				}
				_, err := r.dpClient.EnterpriseV1().DifyPlugins("test-ns").Create(ctx, crd, metav1.CreateOptions{})
				require.NoError(t, err)
			}

			r.deleteInstance(ctx, "inst-1")

			if tc.wantCRDDelete {
				assert.Contains(t, observedRepo.deleted, "cluster-1/inst-1")
			} else {
				assert.Empty(t, observedRepo.deleted)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// TestReconcileChange_InflightGuard
// ---------------------------------------------------------------------------

func TestReconcileChange_InflightGuard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	r, _ := newTestReconciler(t)
	observedRepo := r.observedRepo.(*stubObservedRepo)

	// Pre-store instanceName in inflight map.
	r.inflight.Store("inst-1", struct{}{})

	change := dr.DesiredStateSummary{
		InstanceName: "inst-1",
		Generation:   5,
	}

	r.reconcileChange(ctx, change)

	// observedRepo.Get should NOT have been called because inflight guard returned early.
	assert.Equal(t, int32(0), observedRepo.getCalls.Load(),
		"observedRepo.Get should not be called when instance is inflight")
}

// ---------------------------------------------------------------------------
// TestReconcileConfigDrift_InflightGuard
// ---------------------------------------------------------------------------

func TestReconcileConfigDrift_InflightGuard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	r, _ := newTestReconciler(t)
	stateRepo := r.stateRepo.(*stubStateRepo)

	// Pre-store instanceName in inflight map.
	r.inflight.Store("inst-1", struct{}{})

	r.reconcileConfigDrift(ctx, "inst-1", nil)

	// The inflight guard should have prevented any work.
	// Verify the entry is still present (the LoadOrStore in reconcileConfigDrift
	// saw it was already there and returned early, so no defer cleanup ran).
	_, stillInflight := r.inflight.Load("inst-1")
	assert.True(t, stillInflight, "inflight entry should remain (guard returned early)")

	// Also verify that fullReconcile path was not triggered.
	assert.Equal(t, int32(0), stateRepo.listRecentChangesCalls.Load())
}

// ---------------------------------------------------------------------------
// TestStart_LeaseGating
// ---------------------------------------------------------------------------

func TestStart_LeaseGating(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		leaseAcquired        bool
		wantFullReconcileRun bool
	}{
		"lease_acquired": {
			leaseAcquired:        true,
			wantFullReconcileRun: true,
		},
		"lease_not_acquired": {
			leaseAcquired:        false,
			wantFullReconcileRun: false,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			stateRepo := &stubStateRepo{
				states:     make(map[string]*dr.DesiredState),
				liveStates: make(map[string]*dr.DesiredState),
			}
			heartbeatRepo := &stubHeartbeatRepo{acquireResult: tc.leaseAcquired}

			r, _ := newTestReconciler(t, func(r *Reconciler) {
				r.stateRepo = stateRepo
				r.heartbeatRepo = heartbeatRepo
				r.interval = 24 * time.Hour // large interval so ticker doesn't fire
			})

			// Use a short-lived context so Start() exits after initial lease attempt.
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()

			r.Start(ctx)

			if tc.wantFullReconcileRun {
				assert.Greater(t, stateRepo.listRecentChangesCalls.Load(), int32(0),
					"fullReconcile should have called stateRepo.ListPendingChanges")
			} else {
				assert.Equal(t, int32(0), stateRepo.listRecentChangesCalls.Load(),
					"fullReconcile should NOT run when lease is not acquired")
			}
		})
	}
}

// ---------------------------------------------------------------------------
// TestGCSoftDeleted_SafeDelete
// ---------------------------------------------------------------------------

func TestGCSoftDeleted_SafeDelete(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	now := time.Now()
	old := now.Add(-25 * time.Hour) // older than 24h retention

	tests := map[string]struct {
		observedClusters int // number of clusters still observing
		activeClusters   []dr.ClusterHeartbeat
		wantHardDelete   bool
	}{
		"no_clusters_observing_all_seen": {
			observedClusters: 0,
			activeClusters: []dr.ClusterHeartbeat{
				{ClusterID: "cluster-A", LastSeenAt: now}, // seen after deleted_at
			},
			wantHardDelete: true,
		},
		"no_clusters_observing_no_active": {
			observedClusters: 0,
			activeClusters:   nil, // no active clusters
			wantHardDelete:   true,
		},
		"one_cluster_still_observing": {
			observedClusters: 1,
			activeClusters: []dr.ClusterHeartbeat{
				{ClusterID: "cluster-A", LastSeenAt: now},
			},
			wantHardDelete: false,
		},
		"active_cluster_not_seen_since_delete": {
			observedClusters: 0,
			activeClusters: []dr.ClusterHeartbeat{
				{ClusterID: "cluster-A", LastSeenAt: old.Add(-time.Hour)}, // seen BEFORE deleted_at
			},
			wantHardDelete: false,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			hbRepo := &stubHeartbeatRepo{
				acquireResult:  true,
				activeClusters: tc.activeClusters,
			}

			r, _ := newTestReconciler(t, func(r *Reconciler) {
				r.heartbeatRepo = hbRepo
			})

			stateRepo := r.stateRepo.(*stubStateRepo)
			stateRepo.deletedRows = []dr.DesiredStateSummary{
				{InstanceName: "inst-1", DeletedAt: &old, Generation: 5},
			}

			observedRepo := r.observedRepo.(*stubObservedRepo)
			for i := range tc.observedClusters {
				clusterID := fmt.Sprintf("cluster-%d", i+10)
				observedRepo.observed[clusterID+"/inst-1"] = &dr.ClusterObserved{
					ClusterID:    clusterID,
					InstanceName: "inst-1",
				}
			}

			r.gcSoftDeleted(ctx)

			stateRepo.mu.Lock()
			hardDeleted := stateRepo.hardDeleted
			stateRepo.mu.Unlock()

			if tc.wantHardDelete {
				assert.Contains(t, hardDeleted, "inst-1",
					"state should be hard-deleted when safe")
			} else {
				assert.NotContains(t, hardDeleted, "inst-1",
					"state should NOT be hard-deleted when unsafe")
			}
		})
	}
}

// ---------------------------------------------------------------------------
// TestGCSoftDeleted_CursorProgression
// ---------------------------------------------------------------------------

func TestGCSoftDeleted_CursorProgression(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	now := time.Now()
	old := now.Add(-25 * time.Hour)

	// Two rows with the same deleted_at. One is skipped (cluster still observing),
	// the other is eligible. The cursor must advance past the skipped row.
	hbRepo := &stubHeartbeatRepo{
		acquireResult:  true,
		activeClusters: nil, // no active clusters
	}

	r, _ := newTestReconciler(t, func(r *Reconciler) {
		r.heartbeatRepo = hbRepo
	})

	stateRepo := r.stateRepo.(*stubStateRepo)
	stateRepo.deletedRows = []dr.DesiredStateSummary{
		{InstanceName: "inst-a", DeletedAt: &old, Generation: 1},
		{InstanceName: "inst-b", DeletedAt: &old, Generation: 2},
	}

	observedRepo := r.observedRepo.(*stubObservedRepo)
	// inst-a still has a cluster observing — should be skipped.
	observedRepo.observed["cluster-99/inst-a"] = &dr.ClusterObserved{
		ClusterID:    "cluster-99",
		InstanceName: "inst-a",
	}

	r.gcSoftDeleted(ctx)

	stateRepo.mu.Lock()
	hardDeleted := stateRepo.hardDeleted
	stateRepo.mu.Unlock()

	assert.NotContains(t, hardDeleted, "inst-a",
		"inst-a should be skipped (cluster still observing)")
	assert.Contains(t, hardDeleted, "inst-b",
		"inst-b should be hard-deleted")
}

// ---------------------------------------------------------------------------
// TestDeadLetter_PromotionAndRecovery
// ---------------------------------------------------------------------------

func TestDeadLetter_PromotionAndRecovery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	imageRef := "registry.example.com/plugin:v1"

	t.Run("promoted_after_threshold_failures", func(t *testing.T) {
		t.Parallel()

		r, api := newTestReconciler(t)
		api.failCreate.Store(true) // inject CRD create failure
		stateRepo := r.stateRepo.(*stubStateRepo)
		observedRepo := r.observedRepo.(*stubObservedRepo)

		stateRepo.states["inst-1"] = &dr.DesiredState{
			InstanceName: "inst-1",
			Generation:   3,
			ImageRef:     &imageRef,
			PluginID:     "test-plugin",
			PluginUID:    "test-plugin-uid",
			Builder:      "default",
		}

		// Simulate 4 prior failures (attemptCount=4 in observed).
		observedRepo.observed["cluster-1/inst-1"] = &dr.ClusterObserved{
			ClusterID:          "cluster-1",
			InstanceName:       "inst-1",
			ObservedGeneration: 2,
			LastStatus:         dr.ObservedStatusError,
			AttemptCount:       4,
		}

		change := dr.DesiredStateSummary{
			InstanceName: "inst-1",
			Generation:   3,
		}
		r.reconcileChange(ctx, change)

		// After 5th failure (4+1=5 >= threshold), should be dead_letter.
		obs := observedRepo.observed["cluster-1/inst-1"]
		require.NotNil(t, obs)
		assert.Equal(t, dr.ObservedStatusDeadLetter, obs.LastStatus)
		assert.Equal(t, 5, obs.AttemptCount)
	})

	t.Run("first_failure_records_attempt_1", func(t *testing.T) {
		t.Parallel()

		r, api := newTestReconciler(t)
		api.failCreate.Store(true) // inject CRD create failure
		stateRepo := r.stateRepo.(*stubStateRepo)
		observedRepo := r.observedRepo.(*stubObservedRepo)

		stateRepo.states["inst-2"] = &dr.DesiredState{
			InstanceName: "inst-2",
			Generation:   1,
			ImageRef:     &imageRef,
			PluginID:     "test-plugin",
			PluginUID:    "test-plugin-uid",
			Builder:      "default",
		}

		// No prior observed record — first ever reconcile.
		change := dr.DesiredStateSummary{
			InstanceName: "inst-2",
			Generation:   1,
		}
		r.reconcileChange(ctx, change)

		obs := observedRepo.observed["cluster-1/inst-2"]
		require.NotNil(t, obs)
		assert.Equal(t, dr.ObservedStatusError, obs.LastStatus)
		assert.Equal(t, 1, obs.AttemptCount, "first failure should record attemptCount=1")
	})

	t.Run("dead_letter_recovered_on_new_generation", func(t *testing.T) {
		t.Parallel()

		r, api := newTestReconciler(t)
		api.failCreate.Store(true) // inject CRD create failure
		stateRepo := r.stateRepo.(*stubStateRepo)
		observedRepo := r.observedRepo.(*stubObservedRepo)

		stateRepo.states["inst-3"] = &dr.DesiredState{
			InstanceName: "inst-3",
			Generation:   5, // bumped by restart
			ImageRef:     &imageRef,
			PluginID:     "test-plugin",
			PluginUID:    "test-plugin-uid",
			Builder:      "default",
		}

		// Instance was dead-lettered at generation 3.
		observedRepo.observed["cluster-1/inst-3"] = &dr.ClusterObserved{
			ClusterID:          "cluster-1",
			InstanceName:       "inst-3",
			ObservedGeneration: 3,
			LastStatus:         dr.ObservedStatusDeadLetter,
			AttemptCount:       5,
		}

		change := dr.DesiredStateSummary{
			InstanceName: "inst-3",
			Generation:   5, // new generation > observed (3)
		}
		r.reconcileChange(ctx, change)

		// Should have attempted reconciliation (not skipped).
		// The apply fails (wrong namespace), recording error with attemptCount=6.
		obs := observedRepo.observed["cluster-1/inst-3"]
		require.NotNil(t, obs)
		assert.Equal(t, dr.ObservedStatusDeadLetter, obs.LastStatus,
			"dead-lettered instance should be retried on new generation, hits threshold again")
		assert.Equal(t, 6, obs.AttemptCount)
	})

	t.Run("dead_letter_skipped_when_same_generation", func(t *testing.T) {
		t.Parallel()

		r, _ := newTestReconciler(t)
		observedRepo := r.observedRepo.(*stubObservedRepo)

		// Instance dead-lettered at generation 3, change also at 3.
		observedRepo.observed["cluster-1/inst-4"] = &dr.ClusterObserved{
			ClusterID:          "cluster-1",
			InstanceName:       "inst-4",
			ObservedGeneration: 3,
			LastStatus:         dr.ObservedStatusDeadLetter,
			AttemptCount:       5,
		}

		change := dr.DesiredStateSummary{
			InstanceName: "inst-4",
			Generation:   3, // same as observed — should stay dead-lettered
		}
		r.reconcileChange(ctx, change)

		// Observed should be unchanged — still dead_letter.
		obs := observedRepo.observed["cluster-1/inst-4"]
		require.NotNil(t, obs)
		assert.Equal(t, dr.ObservedStatusDeadLetter, obs.LastStatus)
		assert.Equal(t, 5, obs.AttemptCount, "should not have been retried")
	})
}

// ---------------------------------------------------------------------------
// TestReconcileInstance_Success
// ---------------------------------------------------------------------------

func TestReconcileInstance_Success(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	imageRef := "registry.example.com/plugin:v1"
	r, _ := newTestReconciler(t)
	stateRepo := r.stateRepo.(*stubStateRepo)
	configRepo := r.configRepo.(*stubConfigRepo)
	observedRepo := r.observedRepo.(*stubObservedRepo)

	stateRepo.states["inst-1"] = &dr.DesiredState{
		InstanceName: "inst-1",
		Generation:   2,
		ImageRef:     &imageRef,
		PluginID:     "test-plugin",
		PluginUID:    "test-plugin-uid",
		DisplayName:  "Test Plugin",
		Builder:      "default",
	}
	configRepo.configs["inst-1"] = &dr.DesiredConfig{
		InstanceName:  "inst-1",
		EnvJSON:       "{}",
		ResourceJSON:  "{}",
		Replica:       1,
		ConfigVersion: 3,
	}

	r.reconcileInstance(ctx, "inst-1", 2, 1)

	obs := observedRepo.observed["cluster-1/inst-1"]
	require.NotNil(t, obs, "observed record should be created on success")
	assert.Equal(t, dr.ObservedStatusSynced, obs.LastStatus)
	assert.Equal(t, int64(2), obs.ObservedGeneration)
	assert.Equal(t, int64(3), obs.ObservedConfigVer)
	assert.Equal(t, 0, obs.AttemptCount, "success should reset attempt count")
}

// ---------------------------------------------------------------------------
// TestIncrementalConfigReconcile_Drift
// ---------------------------------------------------------------------------

func TestIncrementalConfigReconcile_Drift(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	imageRef := "registry.example.com/plugin:v1"
	r, _ := newTestReconciler(t)
	stateRepo := r.stateRepo.(*stubStateRepo)
	configRepo := r.configRepo.(*stubConfigRepo)
	observedRepo := r.observedRepo.(*stubObservedRepo)

	// Desired state is at generation 2, observed is synced at gen 2.
	stateRepo.states["inst-1"] = &dr.DesiredState{
		InstanceName: "inst-1",
		Generation:   2,
		ImageRef:     &imageRef,
		PluginID:     "test-plugin",
		PluginUID:    "test-plugin-uid",
		DisplayName:  "Test Plugin",
		Builder:      "default",
	}

	now := time.Now()
	// Config is at version 5, but observed only has config_ver 3.
	configRepo.configs["inst-1"] = &dr.DesiredConfig{
		InstanceName:  "inst-1",
		EnvJSON:       "{}",
		ResourceJSON:  "{}",
		Replica:       1,
		ConfigVersion: 5,
		UpdatedAt:     now,
	}
	configRepo.recent = []dr.DesiredConfigSummary{
		{
			InstanceName:  "inst-1",
			ConfigVersion: 5,
			UpdatedAt:     now,
		},
	}

	observedRepo.observed["cluster-1/inst-1"] = &dr.ClusterObserved{
		ClusterID:          "cluster-1",
		InstanceName:       "inst-1",
		ObservedGeneration: 2,
		ObservedConfigVer:  3, // behind config version 5
		LastStatus:         dr.ObservedStatusSynced,
	}

	r.incrementalConfigReconcile(ctx)

	// The reconciler should detect the drift and update the observed record.
	obs := observedRepo.observed["cluster-1/inst-1"]
	require.NotNil(t, obs)
	// After config drift reconciliation succeeds, config version should be updated.
	assert.Equal(t, int64(5), obs.ObservedConfigVer,
		"observed config version should be updated after config drift reconcile")
	assert.Equal(t, dr.ObservedStatusSynced, obs.LastStatus)
}

// ---------------------------------------------------------------------------
// TestBackfill_SkipFullWhenCRCMatch — CRC matches: seq runs, state/config skipped
// ---------------------------------------------------------------------------

func TestBackfill_SkipFullWhenCRCMatch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	r, _ := newTestReconciler(t)
	inf := r.informer.(*fakeInformer)

	// Add an eligible CR.
	inf.objects["test-ns/inst-a"] = &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "inst-a",
			Namespace: "test-ns",
			Labels: map[string]string{
				"runner":   "k8s",
				"pluginId": "my-plugin",
			},
			Annotations: map[string]string{
				"enterprise.dify.ai/plugin-unique-identifier": "uid-abc",
			},
		},
		Spec: plugincrdv1.DifyPluginSpec{
			Runner: plugincrdv1.Runner{
				K8sPod: plugincrdv1.K8sPod{Image: "img:v1", Replica: 1},
			},
		},
		Status: plugincrdv1.DifyPluginStatus{State: plugincrdv1.PluginStateRunning},
	}

	// Pre-compute the CRC so it matches.
	eligible := r.classifyAll(listInformerCRs(t, inf, "test-ns"), false)
	crc := computeCRC(eligible)

	heartbeatRepo := r.heartbeatRepo.(*stubHeartbeatRepo)
	heartbeatRepo.backfillCRC = crc   // stored CRC matches
	heartbeatRepo.bootstrapped = true // already initialized

	err := r.backfillExistingCRs(ctx)
	require.NoError(t, err)

	// State/config should NOT have been called.
	stateRepo := r.stateRepo.(*stubStateRepo)
	stateRepo.mu.Lock()
	backfilled := stateRepo.backfillCalls
	stateRepo.mu.Unlock()
	assert.Empty(t, backfilled, "should not run full backfill when CRC matches")

	// Seq should still have been backfilled.
	seqRepo := r.seqRepo.(*stubSeqRepo)
	seqRepo.mu.Lock()
	seqVal := seqRepo.seqs["my-plugin"]
	seqRepo.mu.Unlock()
	assert.Equal(t, int64(1), seqVal, "seq backfill should always run")

	// Meta should NOT have been updated (we skipped).
	assert.False(t, heartbeatRepo.metaUpdated, "should not update meta when CRC matches")
}

// ---------------------------------------------------------------------------
// TestBackfill_RunsFullWhenCRCMismatch — CRC differs: full backfill + update CRC
// ---------------------------------------------------------------------------

func TestBackfill_RunsFullWhenCRCMismatch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	r, _ := newTestReconciler(t)
	inf := r.informer.(*fakeInformer)

	inf.objects["test-ns/inst-b"] = &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "inst-b",
			Namespace: "test-ns",
			Labels: map[string]string{
				"runner":   "k8s",
				"pluginId": "plugB",
			},
			Annotations: map[string]string{
				"enterprise.dify.ai/plugin-unique-identifier": "uid-bbb",
			},
		},
		Spec: plugincrdv1.DifyPluginSpec{
			Runner: plugincrdv1.Runner{
				K8sPod: plugincrdv1.K8sPod{Image: "img:v2", Replica: 1},
			},
		},
		Status: plugincrdv1.DifyPluginStatus{State: plugincrdv1.PluginStateRunning},
	}

	heartbeatRepo := r.heartbeatRepo.(*stubHeartbeatRepo)
	heartbeatRepo.backfillCRC = 99999 // stale CRC — will mismatch

	err := r.backfillExistingCRs(ctx)
	require.NoError(t, err)

	// State should have been backfilled.
	stateRepo := r.stateRepo.(*stubStateRepo)
	stateRepo.mu.Lock()
	backfilled := stateRepo.backfillCalls
	stateRepo.mu.Unlock()
	assert.Contains(t, backfilled, "inst-b")

	// Config should have been backfilled.
	configRepo := r.configRepo.(*stubConfigRepo)
	configRepo.mu.Lock()
	configCalls := configRepo.createIfAbsentCalls
	configRepo.mu.Unlock()
	assert.Contains(t, configCalls, "inst-b")

	// Meta should have been updated with the new CRC.
	assert.True(t, heartbeatRepo.metaUpdated, "should update meta after full backfill")
	assert.NotEqual(t, uint32(99999), heartbeatRepo.updatedCRC, "CRC should be updated to current value")
	assert.NotZero(t, heartbeatRepo.updatedCRC, "CRC should be non-zero for non-empty eligible set")
}

// ---------------------------------------------------------------------------
// TestBackfill_RunsFullWhenFirstBoot — storedCRC=0: always runs full backfill
// ---------------------------------------------------------------------------

func TestBackfill_RunsFullWhenFirstBoot(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	r, _ := newTestReconciler(t)
	inf := r.informer.(*fakeInformer)

	inf.objects["test-ns/inst-c"] = &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "inst-c",
			Namespace: "test-ns",
			Labels: map[string]string{
				"runner":   "k8s",
				"pluginId": "plugC",
			},
			Annotations: map[string]string{
				"enterprise.dify.ai/plugin-unique-identifier": "uid-ccc",
			},
		},
		Spec: plugincrdv1.DifyPluginSpec{
			Runner: plugincrdv1.Runner{
				K8sPod: plugincrdv1.K8sPod{Image: "img:v3", Replica: 1},
			},
		},
		Status: plugincrdv1.DifyPluginStatus{State: plugincrdv1.PluginStateRunning},
	}

	heartbeatRepo := r.heartbeatRepo.(*stubHeartbeatRepo)
	// backfillCRC defaults to 0 — first boot

	err := r.backfillExistingCRs(ctx)
	require.NoError(t, err)

	stateRepo := r.stateRepo.(*stubStateRepo)
	stateRepo.mu.Lock()
	backfilled := stateRepo.backfillCalls
	stateRepo.mu.Unlock()
	assert.Contains(t, backfilled, "inst-c", "should run full backfill on first boot")

	assert.True(t, heartbeatRepo.metaUpdated, "should update meta on first boot")
	assert.True(t, heartbeatRepo.markedBootstrapped, "should mark bootstrapped on first boot")
}

// ---------------------------------------------------------------------------
// TestBackfill_EligibleCRs
// ---------------------------------------------------------------------------

func TestBackfill_EligibleCRs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	r, _ := newTestReconciler(t)
	inf := r.informer.(*fakeInformer)

	// Eligible CR: K8s runner, not managed by DR, running, has pluginId + pluginUID.
	inf.objects["test-ns/inst-good"] = &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "inst-good",
			Namespace: "test-ns",
			Labels: map[string]string{
				"runner":   "k8s",
				"pluginId": "my-plugin",
				"builder":  "kaniko",
			},
			Annotations: map[string]string{
				"enterprise.dify.ai/plugin-unique-identifier": "uid-123",
			},
		},
		Spec: plugincrdv1.DifyPluginSpec{
			Runner: plugincrdv1.Runner{
				K8sPod: plugincrdv1.K8sPod{
					Image:   "registry.example.com/plugin:v1",
					Replica: 2,
				},
			},
		},
		Status: plugincrdv1.DifyPluginStatus{
			State: plugincrdv1.PluginStateRunning,
		},
	}

	err := r.backfillExistingCRs(ctx)
	require.NoError(t, err)

	stateRepo := r.stateRepo.(*stubStateRepo)
	stateRepo.mu.Lock()
	backfilled := stateRepo.backfillCalls
	stateRepo.mu.Unlock()
	assert.Contains(t, backfilled, "inst-good")

	configRepo := r.configRepo.(*stubConfigRepo)
	configRepo.mu.Lock()
	configCalls := configRepo.createIfAbsentCalls
	configRepo.mu.Unlock()
	assert.Contains(t, configCalls, "inst-good")

	heartbeatRepo := r.heartbeatRepo.(*stubHeartbeatRepo)
	assert.True(t, heartbeatRepo.markedBootstrapped, "should mark bootstrapped on zero errors")
}

// ---------------------------------------------------------------------------
// TestBackfill_SkipsIneligibleCRs
// ---------------------------------------------------------------------------

func TestBackfill_SkipsIneligibleCRs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	r, _ := newTestReconciler(t)
	inf := r.informer.(*fakeInformer)

	// Non-K8s runner (lambda).
	inf.objects["test-ns/inst-lambda"] = &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "inst-lambda",
			Namespace: "test-ns",
			Labels: map[string]string{
				"runner":   "lambda",
				"pluginId": "p1",
			},
			Annotations: map[string]string{
				"enterprise.dify.ai/plugin-unique-identifier": "uid-1",
			},
		},
		Status: plugincrdv1.DifyPluginStatus{State: plugincrdv1.PluginStateRunning},
	}

	// Already managed by DR.
	inf.objects["test-ns/inst-managed"] = &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "inst-managed",
			Namespace: "test-ns",
			Labels: map[string]string{
				"runner":   "k8s",
				"pluginId": "p2",
			},
			Annotations: map[string]string{
				"enterprise.dify.ai/plugin-unique-identifier": "uid-2",
				"enterprise.dify.ai/managed-by":               "dr-reconciler",
			},
		},
		Status: plugincrdv1.DifyPluginStatus{State: plugincrdv1.PluginStateRunning},
	}

	// BuildFailed.
	inf.objects["test-ns/inst-failed"] = &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "inst-failed",
			Namespace: "test-ns",
			Labels: map[string]string{
				"runner":   "k8s",
				"pluginId": "p3",
			},
			Annotations: map[string]string{
				"enterprise.dify.ai/plugin-unique-identifier": "uid-3",
			},
		},
		Status: plugincrdv1.DifyPluginStatus{State: plugincrdv1.PluginStateBuildFailed},
	}

	// Missing pluginId label.
	inf.objects["test-ns/inst-nolabel"] = &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "inst-nolabel",
			Namespace: "test-ns",
			Labels: map[string]string{
				"runner": "k8s",
			},
			Annotations: map[string]string{
				"enterprise.dify.ai/plugin-unique-identifier": "uid-4",
			},
		},
		Status: plugincrdv1.DifyPluginStatus{State: plugincrdv1.PluginStateRunning},
	}

	// Missing pluginUID annotation.
	inf.objects["test-ns/inst-nouid"] = &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "inst-nouid",
			Namespace: "test-ns",
			Labels: map[string]string{
				"runner":   "k8s",
				"pluginId": "p5",
			},
			Annotations: map[string]string{},
		},
		Status: plugincrdv1.DifyPluginStatus{State: plugincrdv1.PluginStateRunning},
	}

	// Simulate post-bootstrap behavior: DR-managed CRs are excluded from state/config.
	heartbeatRepo := r.heartbeatRepo.(*stubHeartbeatRepo)
	heartbeatRepo.bootstrapped = true

	err := r.backfillExistingCRs(ctx)
	require.NoError(t, err)

	stateRepo := r.stateRepo.(*stubStateRepo)
	stateRepo.mu.Lock()
	backfilled := stateRepo.backfillCalls
	stateRepo.mu.Unlock()

	assert.Empty(t, backfilled, "no CRs should be backfilled since all are ineligible")
}

// ---------------------------------------------------------------------------
// TestBackfill_InitStateHasNilImageRef
// ---------------------------------------------------------------------------

func TestBackfill_InitStateHasNilImageRef(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	var calls []backfillTrackingCall

	r, _ := newTestReconciler(t)
	inf := r.informer.(*fakeInformer)

	// CR in Init state — imageRef should be nil.
	inf.objects["test-ns/inst-init"] = &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "inst-init",
			Namespace: "test-ns",
			Labels: map[string]string{
				"runner":   "k8s",
				"pluginId": "p1",
			},
			Annotations: map[string]string{
				"enterprise.dify.ai/plugin-unique-identifier": "uid-1",
			},
		},
		Spec: plugincrdv1.DifyPluginSpec{
			Runner: plugincrdv1.Runner{
				K8sPod: plugincrdv1.K8sPod{
					Image:   "registry.example.com/plugin:v1",
					Replica: 1,
				},
			},
		},
		Status: plugincrdv1.DifyPluginStatus{State: plugincrdv1.PluginStateInit},
	}

	stateRepo := &stubStateRepo{
		states:     make(map[string]*dr.DesiredState),
		liveStates: make(map[string]*dr.DesiredState),
	}
	trackingStateRepo := &trackingBackfillStateRepo{
		stubStateRepo: stateRepo,
		calls:         &calls,
	}
	r.stateRepo = trackingStateRepo

	err := r.backfillExistingCRs(ctx)
	require.NoError(t, err)

	require.Len(t, calls, 1)
	assert.Equal(t, "inst-init", calls[0].instanceName)
	assert.Nil(t, calls[0].imageRef, "Init state CR should have nil imageRef")
}

type backfillTrackingCall struct {
	instanceName string
	imageRef     *string
}

// trackingBackfillStateRepo wraps stubStateRepo but records BackfillUpsert calls
// with their imageRef argument.
type trackingBackfillStateRepo struct {
	*stubStateRepo
	calls *[]backfillTrackingCall
}

func (t *trackingBackfillStateRepo) BackfillUpsert(_ context.Context, input dr.InsertStateInput, imageRef *string) error {
	*t.calls = append(*t.calls, backfillTrackingCall{input.InstanceName, imageRef})
	return nil
}
func (t *trackingBackfillStateRepo) BackfillUpsertBatch(_ context.Context, inputs []dr.BackfillStateInput) (int, error) {
	for _, in := range inputs {
		*t.calls = append(*t.calls, backfillTrackingCall{in.InstanceName, in.ImageRef})
	}
	return 0, nil
}

// ---------------------------------------------------------------------------
// TestFullReconcile_SameTimestampCrossPage
// Regression test: when all fingerprints share the same updated_at and exceed
// batchSize, the composite cursor (updated_at, id) must still advance.
// Without the fix, the reconciler would loop forever on the first page.
// ---------------------------------------------------------------------------

func TestFullReconcile_SameTimestampCrossPage(t *testing.T) {
	t.Parallel()

	// All 5 changes share the same updated_at; batchSize = 2.
	sameTS := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	allChanges := []dr.DesiredStateSummary{
		{InstanceName: "inst-a", Generation: 1, UpdatedAt: sameTS},
		{InstanceName: "inst-b", Generation: 1, UpdatedAt: sameTS},
		{InstanceName: "inst-c", Generation: 1, UpdatedAt: sameTS},
		{InstanceName: "inst-d", Generation: 1, UpdatedAt: sameTS},
		{InstanceName: "inst-e", Generation: 1, UpdatedAt: sameTS},
	}

	cursorRepo := &cursorAwareStateRepo{
		stubStateRepo: stubStateRepo{
			states:     make(map[string]*dr.DesiredState),
			liveStates: make(map[string]*dr.DesiredState),
		},
		allChanges: allChanges,
	}

	r, _ := newTestReconciler(t, func(r *Reconciler) {
		r.stateRepo = cursorRepo
		r.heartbeatRepo = &stubHeartbeatRepo{acquireResult: true}
		r.batchSize = 2
		r.interval = 24 * time.Hour
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	r.Start(ctx)

	// Collect all instance names seen across all ListRecentChanges/ListPendingChanges calls.
	seen := cursorRepo.returnedInstances()
	assert.ElementsMatch(t, []string{"inst-a", "inst-b", "inst-c", "inst-d", "inst-e"}, seen,
		"fullReconcile must process all 5 changes across 3 pages despite identical timestamps")
	assert.GreaterOrEqual(t, cursorRepo.callCount.Load(), int32(3),
		"expected at least 3 ListPendingChanges calls for 5 rows with batchSize=2")
}

func TestFullReconcile_NoCandidatesKeepsStateWatermark(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	prevTS := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	prevID := "inst-prev"

	r, _ := newTestReconciler(t, func(r *Reconciler) {
		r.lastStateTS = prevTS
		r.lastStateID = prevID
	})

	// No fingerprints in stubStateRepo => full-reconcile query returns empty.
	r.fullReconcile(ctx)

	assert.Equal(t, prevTS, r.lastStateTS, "state watermark timestamp should remain unchanged when no candidates")
	assert.Equal(t, prevID, r.lastStateID, "state watermark id should remain unchanged when no candidates")
}

// cursorAwareStateRepo wraps stubStateRepo and simulates real composite cursor
// behaviour for ListRecentChanges — it filters allChanges using the
// (afterTS, afterID) cursor just like the real repo.
type cursorAwareStateRepo struct {
	stubStateRepo
	allChanges []dr.DesiredStateSummary

	mu        sync.Mutex
	returned  []string // instance names returned across all calls
	callCount atomic.Int32
}

func (c *cursorAwareStateRepo) ListRecentChanges(_ context.Context, afterTS time.Time, afterID string, limit int) ([]dr.DesiredStateSummary, error) {
	c.callCount.Add(1)

	var result []dr.DesiredStateSummary
	for _, ch := range c.allChanges {
		if afterID != "" {
			// Strict composite: (ts > afterTS) OR (ts == afterTS AND id > afterID)
			if ch.UpdatedAt.After(afterTS) || (ch.UpdatedAt.Equal(afterTS) && ch.InstanceName > afterID) {
				result = append(result, ch)
			}
		} else {
			// Initial scan: ts >= afterTS
			if !ch.UpdatedAt.Before(afterTS) {
				result = append(result, ch)
			}
		}
	}
	if len(result) > limit {
		result = result[:limit]
	}

	c.mu.Lock()
	for _, ch := range result {
		c.returned = append(c.returned, ch.InstanceName)
	}
	c.mu.Unlock()

	return result, nil
}

func (c *cursorAwareStateRepo) ListPendingChanges(ctx context.Context, _ string, afterTS time.Time, afterID string, limit int) ([]dr.DesiredStateSummary, error) {
	return c.ListRecentChanges(ctx, afterTS, afterID, limit)
}

func (c *cursorAwareStateRepo) returnedInstances() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Deduplicate (incremental reconcile may re-scan from the last watermark).
	seen := make(map[string]struct{}, len(c.returned))
	var unique []string
	for _, name := range c.returned {
		if _, ok := seen[name]; !ok {
			seen[name] = struct{}{}
			unique = append(unique, name)
		}
	}
	return unique
}

// ---------------------------------------------------------------------------
// TestParseInstanceSeq
// ---------------------------------------------------------------------------

func TestParseInstanceSeq(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		instanceName string
		pluginID     string
		want         int64
	}{
		"first instance (no suffix)": {
			instanceName: "my-plugin",
			pluginID:     "my-plugin",
			want:         1,
		},
		"second instance": {
			instanceName: "my-plugin--2",
			pluginID:     "my-plugin",
			want:         2,
		},
		"high seq": {
			instanceName: "my-plugin--42",
			pluginID:     "my-plugin",
			want:         42,
		},
		"non-numeric suffix": {
			instanceName: "my-plugin--abc",
			pluginID:     "my-plugin",
			want:         1,
		},
		"unrelated name": {
			instanceName: "other-plugin--3",
			pluginID:     "my-plugin",
			want:         1,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := dr.ParseInstanceSeq(tc.instanceName, tc.pluginID)
			assert.Equal(t, tc.want, got)
		})
	}
}

// ---------------------------------------------------------------------------
// TestBackfill_PopulatesSeqTable
// ---------------------------------------------------------------------------

func TestBackfill_PopulatesSeqTable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	r, _ := newTestReconciler(t)
	inf := r.informer.(*fakeInformer)

	inf.objects["test-ns/my-plugin"] = &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-plugin",
			Namespace: "test-ns",
			Labels: map[string]string{
				"runner":   "k8s",
				"pluginId": "my-plugin",
			},
			Annotations: map[string]string{
				"enterprise.dify.ai/plugin-unique-identifier": "uid-1",
			},
		},
		Spec: plugincrdv1.DifyPluginSpec{
			Runner: plugincrdv1.Runner{
				K8sPod: plugincrdv1.K8sPod{Image: "img:v1", Replica: 1},
			},
		},
		Status: plugincrdv1.DifyPluginStatus{State: plugincrdv1.PluginStateRunning},
	}

	err := r.backfillExistingCRs(ctx)
	require.NoError(t, err)

	seqRepo := r.seqRepo.(*stubSeqRepo)
	seqRepo.mu.Lock()
	defer seqRepo.mu.Unlock()
	assert.Equal(t, int64(1), seqRepo.seqs["my-plugin"],
		"single instance should seed seq=1")
}

// ---------------------------------------------------------------------------
// TestBackfill_MultiInstanceMaxSeq
// ---------------------------------------------------------------------------

func TestBackfill_MultiInstanceMaxSeq(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	r, _ := newTestReconciler(t)
	inf := r.informer.(*fakeInformer)

	makeCR := func(name, pluginID string) *plugincrdv1.DifyPlugin {
		return &plugincrdv1.DifyPlugin{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: "test-ns",
				Labels: map[string]string{
					"runner":   "k8s",
					"pluginId": pluginID,
				},
				Annotations: map[string]string{
					"enterprise.dify.ai/plugin-unique-identifier": "uid-" + name,
				},
			},
			Spec: plugincrdv1.DifyPluginSpec{
				Runner: plugincrdv1.Runner{
					K8sPod: plugincrdv1.K8sPod{Image: "img:v1", Replica: 1},
				},
			},
			Status: plugincrdv1.DifyPluginStatus{State: plugincrdv1.PluginStateRunning},
		}
	}

	// Plugin A has 3 instances.
	inf.objects["test-ns/pluginA"] = makeCR("pluginA", "pluginA")
	inf.objects["test-ns/pluginA--2"] = makeCR("pluginA--2", "pluginA")
	inf.objects["test-ns/pluginA--3"] = makeCR("pluginA--3", "pluginA")

	// Plugin B has 1 instance.
	inf.objects["test-ns/pluginB"] = makeCR("pluginB", "pluginB")

	err := r.backfillExistingCRs(ctx)
	require.NoError(t, err)

	seqRepo := r.seqRepo.(*stubSeqRepo)
	seqRepo.mu.Lock()
	defer seqRepo.mu.Unlock()
	assert.Equal(t, int64(3), seqRepo.seqs["pluginA"],
		"pluginA should have max seq=3 from pluginA--3")
	assert.Equal(t, int64(1), seqRepo.seqs["pluginB"],
		"pluginB should have seq=1 (single instance)")
}

// ---------------------------------------------------------------------------
// TestBackfill_SeqIncludesManagedAndBuildFailed
// ---------------------------------------------------------------------------

func TestBackfill_SeqIncludesManagedAndBuildFailed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	r, _ := newTestReconciler(t)
	inf := r.informer.(*fakeInformer)

	makeCR := func(name, pluginID, managedBy string, state plugincrdv1.PluginState) *plugincrdv1.DifyPlugin {
		annotations := map[string]string{
			"enterprise.dify.ai/plugin-unique-identifier": "uid-" + name,
		}
		if managedBy != "" {
			annotations["enterprise.dify.ai/managed-by"] = managedBy
		}
		return &plugincrdv1.DifyPlugin{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: "test-ns",
				Labels: map[string]string{
					"runner":   "k8s",
					"pluginId": pluginID,
				},
				Annotations: annotations,
			},
			Spec: plugincrdv1.DifyPluginSpec{
				Runner: plugincrdv1.Runner{
					K8sPod: plugincrdv1.K8sPod{Image: "img:v1", Replica: 1},
				},
			},
			Status: plugincrdv1.DifyPluginStatus{State: state},
		}
	}

	// Same plugin has managed + build-failed instances that should still count for seq.
	inf.objects["test-ns/pluginM"] = makeCR("pluginM", "pluginM", "", plugincrdv1.PluginStateRunning)
	inf.objects["test-ns/pluginM--2"] = makeCR("pluginM--2", "pluginM", "dr-reconciler", plugincrdv1.PluginStateRunning)
	inf.objects["test-ns/pluginM--3"] = makeCR("pluginM--3", "pluginM", "dr-reconciler", plugincrdv1.PluginStateBuildFailed)

	// Post-bootstrap: state/config excludes DR-managed CRs.
	heartbeatRepo := r.heartbeatRepo.(*stubHeartbeatRepo)
	heartbeatRepo.bootstrapped = true

	err := r.backfillExistingCRs(ctx)
	require.NoError(t, err)

	seqRepo := r.seqRepo.(*stubSeqRepo)
	seqRepo.mu.Lock()
	assert.Equal(t, int64(3), seqRepo.seqs["pluginM"],
		"seq should include managed/build-failed instances")
	seqRepo.mu.Unlock()

	// Full state/config backfill still excludes DR-managed and build-failed rows.
	stateRepo := r.stateRepo.(*stubStateRepo)
	stateRepo.mu.Lock()
	assert.Contains(t, stateRepo.backfillCalls, "pluginM")
	assert.NotContains(t, stateRepo.backfillCalls, "pluginM--2")
	assert.NotContains(t, stateRepo.backfillCalls, "pluginM--3")
	stateRepo.mu.Unlock()
}

func TestBackfill_FirstBoot_IncludesManagedByForState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	r, _ := newTestReconciler(t)
	inf := r.informer.(*fakeInformer)

	inf.objects["test-ns/pluginX"] = &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "pluginX",
			Namespace: "test-ns",
			Labels: map[string]string{
				"runner":   "k8s",
				"pluginId": "pluginX",
			},
			Annotations: map[string]string{
				"enterprise.dify.ai/plugin-unique-identifier": "uid-pluginX",
				"enterprise.dify.ai/managed-by":               "dr-reconciler",
			},
		},
		Spec: plugincrdv1.DifyPluginSpec{
			Runner: plugincrdv1.Runner{
				K8sPod: plugincrdv1.K8sPod{Image: "img:v1", Replica: 1},
			},
		},
		Status: plugincrdv1.DifyPluginStatus{State: plugincrdv1.PluginStateRunning},
	}

	heartbeatRepo := r.heartbeatRepo.(*stubHeartbeatRepo)
	require.False(t, heartbeatRepo.bootstrapped, "first boot should be unbootstrapped by default")

	err := r.backfillExistingCRs(ctx)
	require.NoError(t, err)

	stateRepo := r.stateRepo.(*stubStateRepo)
	stateRepo.mu.Lock()
	assert.Contains(t, stateRepo.backfillCalls, "pluginX",
		"first bootstrap should include DR-managed CRs for state/config")
	stateRepo.mu.Unlock()
}

// ---------------------------------------------------------------------------
// TestBackfill_NonK8sCRs_NoSeq
// ---------------------------------------------------------------------------

func TestBackfill_NonK8sCRs_NoSeq(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	r, _ := newTestReconciler(t)
	inf := r.informer.(*fakeInformer)

	// Non-K8s runner — should be skipped entirely.
	inf.objects["test-ns/inst-lambda"] = &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "inst-lambda",
			Namespace: "test-ns",
			Labels: map[string]string{
				"runner":   "lambda",
				"pluginId": "p1",
			},
			Annotations: map[string]string{
				"enterprise.dify.ai/plugin-unique-identifier": "uid-1",
			},
		},
		Status: plugincrdv1.DifyPluginStatus{State: plugincrdv1.PluginStateRunning},
	}

	err := r.backfillExistingCRs(ctx)
	require.NoError(t, err)

	seqRepo := r.seqRepo.(*stubSeqRepo)
	seqRepo.mu.Lock()
	defer seqRepo.mu.Unlock()
	assert.Empty(t, seqRepo.seqs, "non-k8s CRs should not produce seq entries")
}

// ---------------------------------------------------------------------------
// TestEncodeEnvJSON
// ---------------------------------------------------------------------------

func TestEncodeEnvJSON(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		input []corev1.EnvVar
		want  string
	}{
		"empty": {
			input: nil,
			want:  "{}",
		},
		"single": {
			input: []corev1.EnvVar{{Name: "FOO", Value: "bar"}},
			want:  `{"FOO":"bar"}`,
		},
		"sorted": {
			input: []corev1.EnvVar{
				{Name: "ZZZ", Value: "last"},
				{Name: "AAA", Value: "first"},
			},
			want: `{"AAA":"first","ZZZ":"last"}`,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := dr.EncodeEnvJSON(tc.input)
			assert.JSONEq(t, tc.want, got)
		})
	}
}

// ---------------------------------------------------------------------------
// TestEncodeResourceJSON
// ---------------------------------------------------------------------------

func TestEncodeResourceJSON(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		input corev1.ResourceRequirements
		want  string
	}{
		"empty": {
			input: corev1.ResourceRequirements{},
			want:  "{}",
		},
		"full": {
			input: corev1.ResourceRequirements{
				Requests: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("100m"),
					corev1.ResourceMemory: resource.MustParse("50Mi"),
				},
				Limits: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("1"),
					corev1.ResourceMemory: resource.MustParse("500Mi"),
				},
			},
			want: `{"cpu_request":"100m","cpu_limit":"1","memory_request":"50Mi","memory_limit":"500Mi"}`,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := dr.EncodeResourceJSON(tc.input)
			assert.JSONEq(t, tc.want, got)
		})
	}
}
