package dr

import "time"

// ── Reconcile loop defaults ─────────────────────────────────────────

const (
	defaultReconcileInterval     = 5 * time.Second
	defaultLeaseDuration         = 30 * time.Second
	defaultFullReconcileInterval = 30 * time.Minute
	defaultGCInterval            = 5 * time.Minute
	defaultBatchSize             = 100 // reconcile + GC shared
	defaultDeadLetterThreshold   = 5
)

// ── GC defaults ─────────────────────────────────────────────────────

const (
	defaultOrphanPendingCutoff = 30 * time.Minute
	defaultSoftDeleteRetention = 24 * time.Hour
)

// ── Backfill defaults (startup one-shot, not configurable) ──────────

const (
	backfillProgressInterval = 200
	backfillBatchSize        = 500
)
