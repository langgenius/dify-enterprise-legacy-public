package dr

import (
	"context"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/plugin/dr"
)

// runGC performs periodic garbage collection of stale desired state rows
// and their associated observed records. Called on a separate ticker from
// the main reconcile loop.
func (r *Reconciler) runGC(ctx context.Context) {
	r.gcOrphanPending(ctx)
	r.gcSoftDeleted(ctx)
}

// gcOrphanPending hard-deletes desired_state rows where the image was never
// built (image_ref is NULL) and the row was created more than
// orphanPendingCutoff ago. These represent crashed or abandoned installs.
func (r *Reconciler) gcOrphanPending(ctx context.Context) {
	cutoff := time.Now().UTC().Add(-r.orphanPendingCutoff)
	n, err := r.stateRepo.DeleteOrphanPending(ctx, cutoff)
	if err != nil {
		r.logger.Error("gc: delete orphan pending failed", "error", err)
		return
	}
	if n > 0 {
		r.logger.Info("gc: cleaned orphan pending rows", "count", n)
	}
}

// gcSoftDeleted hard-deletes desired_state rows that were soft-deleted more
// than softDeleteRetention ago, along with their observed records and config.
//
// Safety: a row is only hard-deleted when ALL of these conditions hold:
//  1. No active cluster still holds an observed record for it (they delete
//     their observed record after removing the CRD in deleteInstance).
//  2. All active clusters have heartbeated at least once since the row was
//     soft-deleted, meaning they had a chance to process the deletion.
//
// If any condition fails, the instance is skipped and retried next GC cycle.
func (r *Reconciler) gcSoftDeleted(ctx context.Context) {
	cutoff := time.Now().UTC().Add(-r.softDeleteRetention)

	// A cluster is considered stale if it hasn't heartbeated within twice the
	// lease duration — this accounts for clock skew and network delays.
	staleClusterThreshold := r.leaseDuration * 2

	// Pre-fetch active clusters once (avoids N+1 per row).
	activeClusters, err := r.heartbeatRepo.ListActive(ctx, staleClusterThreshold)
	if err != nil {
		r.logger.Error("gc: list active clusters failed", "error", err)
		return
	}

	// Cursor-based pagination: track (afterTS, afterID) so the query always
	// advances even when every row in a batch is skipped.
	var cursorTS *time.Time
	var cursorID string

	for {
		if ctx.Err() != nil {
			return
		}

		rows, err := r.stateRepo.ListDeletedOlderThan(ctx, cutoff, cursorTS, cursorID, r.batchSize)
		if err != nil {
			r.logger.Error("gc: list deleted older than failed", "error", err)
			return
		}
		if len(rows) == 0 {
			return
		}

		for _, row := range rows {
			if ctx.Err() != nil {
				return
			}
			instanceName := row.InstanceName

			// Condition 1: no cluster still holds an observed record.
			remaining, err := r.observedRepo.CountByInstance(ctx, instanceName)
			if err != nil {
				r.logger.Error("gc: count observed by instance failed",
					"instance", instanceName,
					"error", err,
				)
				continue
			}
			if remaining > 0 {
				r.logger.Info("gc: skipping hard-delete, clusters still observing",
					"instance", instanceName,
					"remaining_clusters", remaining,
				)
				continue
			}

			// Condition 2: all active clusters have heartbeated after deleted_at,
			// ensuring they've had at least one reconcile cycle to process the delete.
			if row.DeletedAt != nil && !allClustersSeenSince(activeClusters, *row.DeletedAt) {
				r.logger.Info("gc: skipping hard-delete, active cluster may not have processed deletion",
					"instance", instanceName,
				)
				continue
			}

			// Safe to hard-delete.

			if err := r.configRepo.HardDelete(ctx, instanceName); err != nil {
				r.logger.Warn("gc: hard delete config failed",
					"instance", instanceName,
					"error", err,
				)
			}

			if err := r.stateRepo.HardDelete(ctx, instanceName); err != nil {
				r.logger.Error("gc: hard delete state failed",
					"instance", instanceName,
					"error", err,
				)
				continue
			}
			r.logger.Info("gc: hard-deleted stale instance", "instance", instanceName)
		}

		// Advance cursor to the last row in this batch.
		last := rows[len(rows)-1]
		cursorTS = last.DeletedAt
		cursorID = last.InstanceName

		// If we got fewer than the batch size, we've processed everything.
		if len(rows) < r.batchSize {
			return
		}
	}
}

// allClustersSeenSince returns true if every active cluster has a last_seen_at
// timestamp after the given time, meaning it has run at least one reconcile
// cycle since that point. Returns true for an empty cluster list (vacuous
// truth) — when no active clusters exist, GC should proceed.
func allClustersSeenSince(clusters []dr.ClusterHeartbeat, since time.Time) bool {
	for _, c := range clusters {
		if c.LastSeenAt.Before(since) || c.LastSeenAt.Equal(since) {
			return false
		}
	}
	return true
}
