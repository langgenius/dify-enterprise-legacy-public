package dr

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	pluginClient "github.com/langgenius/dify-enterprise/pkg/client/clientset/versioned"
	"github.com/langgenius/dify-enterprise/pkg/kube/informers"
	"github.com/langgenius/dify-enterprise/pkg/plugin/dr"
)

// Reconciler pulls desired state from the database and reconciles K8s
// DifyPlugin CRDs to match. Each connector instance runs its own Reconciler.
type Reconciler struct {
	conf          *config.Bootstrap
	clusterID     string
	namespace     string
	dpClient      *pluginClient.Clientset
	informer      informers.GenericInformer[*plugincrdv1.DifyPlugin]
	stateRepo     dr.DesiredStateRepo
	configRepo    dr.DesiredConfigRepo
	observedRepo  dr.ClusterObservedRepo
	heartbeatRepo dr.ClusterHeartbeatRepo
	seqRepo       dr.InstanceSeqRepo
	applier       *Applier
	logger        *slog.Logger
	interval      time.Duration
	batchSize     int
	holderID      string // unique process identity for lease (clusterID + "-" + uuid)
	leaseDuration time.Duration

	gcInterval            time.Duration
	fullReconcileInterval time.Duration
	deadLetterThreshold   int
	softDeleteRetention   time.Duration
	orphanPendingCutoff   time.Duration // not configurable, uses defaultOrphanPendingCutoff

	// inflight guards against concurrent processing of the same instance.
	// Currently single-goroutine; near-zero cost and ready for future parallel reconcile.
	inflight sync.Map // key: instanceName (string), value: struct{}
	// Composite cursors for incremental scanning. The pair (TS, ID) uniquely
	// identifies the last processed row so pagination never revisits it.
	lastStateTS  time.Time
	lastStateID  string
	lastConfigTS time.Time
	lastConfigID string
}

type reconcilerOptions struct {
	interval              time.Duration
	batchSize             int
	gcInterval            time.Duration
	fullReconcileInterval time.Duration
	deadLetterThreshold   int
	softDeleteRetention   time.Duration
}

func newReconcilerOptions(conf *config.Bootstrap, logger *slog.Logger) reconcilerOptions {
	opts := reconcilerOptions{
		interval:              defaultReconcileInterval,
		batchSize:             defaultBatchSize,
		gcInterval:            defaultGCInterval,
		fullReconcileInterval: defaultFullReconcileInterval,
		deadLetterThreshold:   defaultDeadLetterThreshold,
		softDeleteRetention:   defaultSoftDeleteRetention,
	}

	if conf.PluginDr != nil {
		if conf.PluginDr.ReconcileInterval != nil {
			opts.interval = conf.PluginDr.ReconcileInterval.AsDuration()
		}
		if conf.PluginDr.ReconcileBatchSize > 0 {
			opts.batchSize = int(conf.PluginDr.ReconcileBatchSize)
		}
		if conf.PluginDr.FullReconcileInterval != nil {
			opts.fullReconcileInterval = conf.PluginDr.FullReconcileInterval.AsDuration()
		}
		if conf.PluginDr.GcInterval != nil {
			opts.gcInterval = conf.PluginDr.GcInterval.AsDuration()
		}
		if conf.PluginDr.DeadLetterThreshold > 0 {
			opts.deadLetterThreshold = int(conf.PluginDr.DeadLetterThreshold)
		}
		if conf.PluginDr.SoftDeleteRetention != nil {
			opts.softDeleteRetention = conf.PluginDr.SoftDeleteRetention.AsDuration()
		}
	}

	// Guardrails: keep runtime-critical durations positive to avoid ticker panic
	// and unsafe retention behavior.
	const minDuration = time.Second
	if opts.interval < minDuration {
		logger.Warn("reconcile_interval too low, clamping to minimum",
			"configured", opts.interval,
			"minimum", minDuration,
		)
		opts.interval = minDuration
	}
	if opts.gcInterval < minDuration {
		logger.Warn("gc_interval too low, clamping to minimum",
			"configured", opts.gcInterval,
			"minimum", minDuration,
		)
		opts.gcInterval = minDuration
	}
	if opts.fullReconcileInterval < minDuration {
		logger.Warn("full_reconcile_interval too low, clamping to minimum",
			"configured", opts.fullReconcileInterval,
			"minimum", minDuration,
		)
		opts.fullReconcileInterval = minDuration
	}
	if opts.softDeleteRetention < minDuration {
		logger.Warn("soft_delete_retention too low, clamping to minimum",
			"configured", opts.softDeleteRetention,
			"minimum", minDuration,
		)
		opts.softDeleteRetention = minDuration
	}
	if opts.deadLetterThreshold < 1 {
		logger.Warn("dead_letter_threshold too low, clamping to minimum",
			"configured", opts.deadLetterThreshold,
			"minimum", 1,
		)
		opts.deadLetterThreshold = 1
	}

	return opts
}

// NewReconciler creates a Reconciler with all dependencies.
func NewReconciler(
	conf *config.Bootstrap,
	clusterID string,
	dpClient *pluginClient.Clientset,
	informer informers.GenericInformer[*plugincrdv1.DifyPlugin],
	stateRepo dr.DesiredStateRepo,
	configRepo dr.DesiredConfigRepo,
	observedRepo dr.ClusterObservedRepo,
	heartbeatRepo dr.ClusterHeartbeatRepo,
	seqRepo dr.InstanceSeqRepo,
	logger *slog.Logger,
) *Reconciler {
	opts := newReconcilerOptions(conf, logger)

	l := logger.With("component", "dr.Reconciler", "cluster_id", clusterID)

	return &Reconciler{
		conf:          conf,
		clusterID:     clusterID,
		namespace:     conf.Namespace,
		dpClient:      dpClient,
		informer:      informer,
		stateRepo:     stateRepo,
		configRepo:    configRepo,
		observedRepo:  observedRepo,
		heartbeatRepo: heartbeatRepo,
		seqRepo:       seqRepo,
		applier: &Applier{
			conf:      conf,
			namespace: conf.Namespace,
			dpClient:  dpClient,
			informer:  informer,
			logger:    l,
		},
		logger:                l,
		interval:              opts.interval,
		batchSize:             opts.batchSize,
		holderID:              clusterID + "-" + uuid.New().String(),
		leaseDuration:         defaultLeaseDuration,
		gcInterval:            opts.gcInterval,
		fullReconcileInterval: opts.fullReconcileInterval,
		deadLetterThreshold:   opts.deadLetterThreshold,
		softDeleteRetention:   opts.softDeleteRetention,
		orphanPendingCutoff:   defaultOrphanPendingCutoff,
	}
}

// Start runs the reconciler loop. It performs an initial full reconcile, then
// enters a ticker loop with heartbeat + incremental reconcile. Blocks until
// ctx is cancelled. Only the lease holder performs reconciliation.
func (r *Reconciler) Start(ctx context.Context) {
	r.logger.Info("DR reconciler starting",
		"interval", r.interval,
		"batch_size", r.batchSize,
		"holder_id", r.holderID,
	)

	// Try initial lease + full reconcile.
	acquired, err := r.heartbeatRepo.TryAcquireLease(ctx, r.clusterID, r.holderID, r.leaseDuration)
	if err != nil {
		r.logger.Error("initial lease acquisition failed", "error", err)
	}
	if acquired {
		if err := r.backfillExistingCRs(ctx); err != nil {
			r.logger.Error("backfill existing CRs failed", "error", err)
			// Continue — fullReconcile works with whatever was backfilled.
		}
		r.fullReconcile(ctx)
	}

	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	gcTicker := time.NewTicker(r.gcInterval)
	defer gcTicker.Stop()

	fullReconcileTicker := time.NewTicker(r.fullReconcileInterval)
	defer fullReconcileTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			r.logger.Info("DR reconciler stopped")
			return
		case <-ticker.C:
			acquired, err := r.heartbeatRepo.TryAcquireLease(ctx, r.clusterID, r.holderID, r.leaseDuration)
			if err != nil {
				r.logger.Warn("lease acquisition failed", "error", err)
			}
			if !acquired {
				continue
			}
			r.incrementalReconcile(ctx)
		case <-gcTicker.C:
			acquired, gcErr := r.heartbeatRepo.TryAcquireLease(ctx, r.clusterID, r.holderID, r.leaseDuration)
			if gcErr != nil {
				r.logger.Warn("gc lease acquisition failed", "error", gcErr)
			}
			if !acquired {
				continue
			}
			r.runGC(ctx)
		case <-fullReconcileTicker.C:
			acquired, frErr := r.heartbeatRepo.TryAcquireLease(ctx, r.clusterID, r.holderID, r.leaseDuration)
			if frErr != nil {
				r.logger.Warn("full reconcile lease acquisition failed", "error", frErr)
			}
			if !acquired {
				continue
			}
			r.logger.Info("periodic full reconcile triggered")
			r.lastStateTS = time.Time{}
			r.lastStateID = ""
			r.lastConfigTS = time.Time{}
			r.lastConfigID = ""
			r.fullReconcile(ctx)
		}
	}
}

// fullReconcile scans ALL live desired_state rows and reconciles each.
// Used on startup to catch up on any missed changes.
func (r *Reconciler) fullReconcile(ctx context.Context) {
	r.logger.Info("starting full reconcile")
	prevStateTS, prevStateID := r.lastStateTS, r.lastStateID
	cursorTS := prevStateTS
	cursorID := prevStateID
	total := 0
	processed := false

	for {
		changes, err := r.stateRepo.ListPendingChanges(ctx, r.clusterID, cursorTS, cursorID, r.batchSize)
		if err != nil {
			r.logger.Error("full reconcile: list pending changes failed", "error", err)
			return
		}
		if len(changes) == 0 {
			break
		}

		for _, change := range changes {
			if ctx.Err() != nil {
				return
			}
			r.reconcileChange(ctx, change)
			total++
		}

		// Advance cursor to the last row processed.
		last := changes[len(changes)-1]
		cursorTS = last.UpdatedAt
		cursorID = last.InstanceName
		processed = true

		// If we got fewer than batchSize, we've reached the end.
		if len(changes) < r.batchSize {
			break
		}
	}

	// Only advance watermark when at least one state row was processed.
	// If the SQL pushdown returns no candidates, keep previous watermark to
	// avoid regressing to zero and forcing broad incremental re-scans.
	if processed {
		r.lastStateTS = cursorTS
		r.lastStateID = cursorID
	}

	// Scan config changes accumulated during downtime. lastConfigTS/ID are
	// still zero, so this catches everything.
	r.incrementalConfigReconcile(ctx)

	r.logger.Info("full reconcile completed", "total", total)
}

// incrementalReconcile scans state and config changes since the last scan
// and reconciles each.
func (r *Reconciler) incrementalReconcile(ctx context.Context) {
	r.incrementalStateReconcile(ctx)
	r.incrementalConfigReconcile(ctx)
}

// incrementalStateReconcile scans desired_state changes.
// Only one batch is fetched per tick to provide natural rate-limiting.
// If more than batchSize rows changed, the excess is picked up on subsequent
// ticks via the advancing watermark.
func (r *Reconciler) incrementalStateReconcile(ctx context.Context) {
	changes, err := r.stateRepo.ListRecentChanges(ctx, r.lastStateTS, r.lastStateID, r.batchSize)
	if err != nil {
		r.logger.Error("incremental reconcile: list state changes failed", "error", err)
		return
	}

	for _, change := range changes {
		if ctx.Err() != nil {
			return
		}
		r.reconcileChange(ctx, change)
	}

	if len(changes) > 0 {
		last := changes[len(changes)-1]
		r.lastStateTS = last.UpdatedAt
		r.lastStateID = last.InstanceName
	}
}

// incrementalConfigReconcile scans desired_config changes and triggers
// reconciliation for instances whose config has drifted.
// Like incrementalStateReconcile, only one batch is processed per tick.
func (r *Reconciler) incrementalConfigReconcile(ctx context.Context) {
	configs, err := r.configRepo.ListRecentUpdated(ctx, r.lastConfigTS, r.lastConfigID, r.batchSize)
	if err != nil {
		r.logger.Error("incremental reconcile: list config updates failed", "error", err)
		return
	}

	for _, cfg := range configs {
		if ctx.Err() != nil {
			return
		}
		if cfg.DeletedAt != nil {
			continue
		}
		instanceName := cfg.InstanceName

		// Check if observed config version is behind.
		observed, err := r.observedRepo.Get(ctx, r.clusterID, instanceName)
		if err != nil {
			r.logger.Error("incremental config reconcile: get observed failed",
				"instance", instanceName,
				"error", err,
			)
			continue
		}

		var observedConfigVer int64
		if observed != nil {
			observedConfigVer = observed.ObservedConfigVer
		}

		if cfg.ConfigVersion > observedConfigVer {
			r.reconcileConfigDrift(ctx, instanceName, observed)
		}
	}

	if len(configs) > 0 {
		last := configs[len(configs)-1]
		r.lastConfigTS = last.UpdatedAt
		r.lastConfigID = last.InstanceName
	}
}

// reconcileConfigDrift handles a single config-drift instance with proper
// inflight guard using defer for safe cleanup.
func (r *Reconciler) reconcileConfigDrift(ctx context.Context, instanceName string, observed *dr.ClusterObserved) {
	if _, loaded := r.inflight.LoadOrStore(instanceName, struct{}{}); loaded {
		return
	}
	defer r.inflight.Delete(instanceName)

	desired, err := r.stateRepo.Get(ctx, instanceName)
	if err != nil || desired == nil {
		return
	}
	var observedGen int64
	if observed != nil {
		observedGen = observed.ObservedGeneration
	}
	r.reconcileInstance(ctx, instanceName, desired.Generation, observedGen)
}

// reconcileChange decides whether to apply or delete an instance based on
// its summary.
func (r *Reconciler) reconcileChange(ctx context.Context, change dr.DesiredStateSummary) {
	instanceName := change.InstanceName

	// Concurrency guard: skip if this instance is already being processed.
	if _, loaded := r.inflight.LoadOrStore(instanceName, struct{}{}); loaded {
		return
	}
	defer r.inflight.Delete(instanceName)

	// If soft-deleted, delete the CRD and observed record for this cluster.
	if change.DeletedAt != nil {
		r.deleteInstance(ctx, instanceName)
		return
	}

	// Fetch observed state for this cluster.
	observed, err := r.observedRepo.Get(ctx, r.clusterID, instanceName)
	if err != nil {
		r.logger.Error("reconcile: get observed failed",
			"instance", instanceName,
			"error", err,
		)
		return
	}

	var observedGen int64
	if observed != nil {
		observedGen = observed.ObservedGeneration
	}

	// Skip dead-lettered instances until a new generation is pushed
	// (e.g. restart or config change bumps change.Generation past the
	// last attempted generation, which is advanced on every attempt).
	if observed != nil && observed.LastStatus == dr.ObservedStatusDeadLetter && change.Generation <= observed.LastAttemptedGeneration {
		return
	}

	// Check if we need to reconcile state generation.
	if change.Generation <= observedGen {
		return
	}

	r.reconcileInstance(ctx, instanceName, change.Generation, observedGen)
}

// reconcileInstance loads the full desired state and config, then applies the
// CRD if there is drift. Logs and continues on error.
func (r *Reconciler) reconcileInstance(ctx context.Context, instanceName string, desiredGen, observedGen int64) {
	desired, err := r.stateRepo.Get(ctx, instanceName)
	if err != nil {
		r.logger.Error("reconcile instance: get desired state failed",
			"instance", instanceName,
			"error", err,
		)
		return
	}
	if desired == nil {
		// Row was deleted between fingerprint scan and now.
		return
	}

	// Skip instances without an image (still building).
	if desired.ImageRef == nil || *desired.ImageRef == "" {
		return
	}

	// Soft-deleted — clean up.
	if desired.DeletedAt != nil {
		r.deleteInstance(ctx, instanceName)
		return
	}

	cfg, err := r.configRepo.Get(ctx, instanceName)
	if err != nil {
		r.logger.Error("reconcile instance: get desired config failed",
			"instance", instanceName,
			"error", err,
		)
		return
	}

	if err := r.applier.applyInstance(ctx, desired, cfg); err != nil {
		r.logger.Error("reconcile instance: apply failed",
			"instance", instanceName,
			"error", err,
		)
		// Report error to observed table; promote to dead_letter after threshold.
		attemptCount := 1
		if obs, _ := r.observedRepo.Get(ctx, r.clusterID, instanceName); obs != nil {
			attemptCount = obs.AttemptCount + 1
		}
		status := dr.ObservedStatusError
		if attemptCount >= r.deadLetterThreshold {
			status = dr.ObservedStatusDeadLetter
			r.logger.Warn("reconcile instance: moved to dead letter",
				"instance", instanceName,
				"attempts", attemptCount,
			)
		}
		_ = r.observedRepo.Upsert(ctx, dr.ClusterObservedUpsert{
			ClusterID:              r.clusterID,
			InstanceName:           instanceName,
			ObservedGeneration:     observedGen, // keep original — not successfully applied
			LastAttemptedGeneration: desiredGen,  // record what we tried
			LastStatus:             status,
			LastError:              err.Error(),
			AttemptCount:           attemptCount,
		})
		return
	}

	// Report success to observed table.
	var configVer int64
	if cfg != nil {
		configVer = cfg.ConfigVersion
	}
	if err := r.observedRepo.Upsert(ctx, dr.ClusterObservedUpsert{
		ClusterID:              r.clusterID,
		InstanceName:           instanceName,
		ObservedGeneration:     desired.Generation,
		ObservedConfigVer:      configVer,
		LastAttemptedGeneration: desired.Generation,
		LastStatus:             dr.ObservedStatusSynced,
		LastError:              "",
		AttemptCount:           0,
	}); err != nil {
		r.logger.Error("reconcile instance: upsert observed failed",
			"instance", instanceName,
			"error", err,
		)
	}
}

// deleteInstance removes the CRD from K8s and cleans up the observed record
// for this cluster only. Re-reads desired state (fencing) to avoid deleting
// an instance that was revived between the scan and this call.
func (r *Reconciler) deleteInstance(ctx context.Context, instanceName string) {
	// Fencing: re-read desired state to confirm deletion is still intended.
	live, err := r.stateRepo.GetLive(ctx, instanceName)
	if err != nil {
		r.logger.Error("delete instance: fencing check failed",
			"instance", instanceName,
			"error", err,
		)
		return
	}
	if live != nil && live.DeletedAt == nil {
		// Instance was revived between scan and delete — skip.
		r.logger.Info("delete instance: skipped, instance was revived",
			"instance", instanceName,
		)
		return
	}

	if err := r.applier.deleteInstanceCRD(ctx, instanceName); err != nil {
		r.logger.Error("delete instance: delete CRD failed",
			"instance", instanceName,
			"error", err,
		)
		return
	}

	// Only delete this cluster's observed record, not all clusters'.
	existing, err := r.observedRepo.Get(ctx, r.clusterID, instanceName)
	if err != nil {
		r.logger.Error("delete instance: get observed failed",
			"instance", instanceName,
			"error", err,
		)
		return
	}
	if existing != nil {
		if _, err := r.observedRepo.DeleteByClusterAndInstance(ctx, r.clusterID, instanceName); err != nil {
			r.logger.Error("delete instance: delete observed failed",
				"instance", instanceName,
				"error", err,
			)
		}
	}
}
