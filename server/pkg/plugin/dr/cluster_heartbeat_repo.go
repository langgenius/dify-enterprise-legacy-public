package dr

import (
	"context"
	"errors"
	"fmt"
	"time"

	plugin_ent "github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/pluginclusterheartbeat"
)

// Cluster state constants.
const (
	ClusterStateActive         = "active"
	ClusterStateDecommissioned = "decommissioned"
)

// ClusterHeartbeatRepo manages cluster heartbeat and reconciler lease.
type ClusterHeartbeatRepo interface {
	// Upsert creates or updates the heartbeat for a cluster.
	Upsert(ctx context.Context, clusterID string) error
	// TryAcquireLease attempts to acquire or renew the reconciler lease.
	// Returns true if this holder now owns the lease.
	TryAcquireLease(ctx context.Context, clusterID, holderID string, leaseDuration time.Duration) (bool, error)
	// ListActive returns clusters with heartbeat within the given duration.
	ListActive(ctx context.Context, staleAfter time.Duration) ([]ClusterHeartbeat, error)
	// Decommission marks a cluster as decommissioned.
	Decommission(ctx context.Context, clusterID string) error
	// IsBootstrapped returns true if the cluster has completed its initial
	// backfill of existing CRs into the desired state tables.
	IsBootstrapped(ctx context.Context, clusterID string) (bool, error)
	// MarkBootstrapped records that the cluster has completed its initial backfill.
	MarkBootstrapped(ctx context.Context, clusterID string) error
	// GetBackfillCRC returns the stored CRC32 fingerprint for the cluster's
	// backfill state. Returns (0, nil) if the row does not exist.
	GetBackfillCRC(ctx context.Context, clusterID string) (uint32, error)
	// UpdateBackfillMeta updates both backfill_crc and bootstrapped_at atomically.
	UpdateBackfillMeta(ctx context.Context, clusterID string, crc uint32) error
}

type clusterHeartbeatRepo struct {
	client *plugin_ent.Client
}

func NewClusterHeartbeatRepo(client *plugin_ent.Client) ClusterHeartbeatRepo {
	return &clusterHeartbeatRepo{client: client}
}

func (r *clusterHeartbeatRepo) Upsert(ctx context.Context, clusterID string) error {
	now := time.Now().UTC()

	// Try create first to avoid TOCTOU race. If the row already exists
	// a ConstraintError is returned — fall through to the update path.
	err := r.client.PluginClusterHeartbeat.Create().
		SetID(clusterID).
		SetLastSeenAt(now).
		SetState(ClusterStateActive).
		Exec(ctx)
	if err == nil {
		return nil
	}
	var ce *plugin_ent.ConstraintError
	if !errors.As(err, &ce) {
		return fmt.Errorf("create heartbeat %s: %w", clusterID, err)
	}

	return r.client.PluginClusterHeartbeat.UpdateOneID(clusterID).
		SetLastSeenAt(now).
		Exec(ctx)
}

func (r *clusterHeartbeatRepo) TryAcquireLease(ctx context.Context, clusterID, holderID string, leaseDuration time.Duration) (bool, error) {
	now := time.Now().UTC()
	leaseUntil := now.Add(leaseDuration)

	// First ensure the heartbeat row exists.
	if err := r.Upsert(ctx, clusterID); err != nil {
		return false, err
	}

	// Try to acquire or renew: only if lease is expired or we already hold it.
	n, err := r.client.PluginClusterHeartbeat.Update().
		Where(
			pluginclusterheartbeat.ID(clusterID),
			pluginclusterheartbeat.Or(
				pluginclusterheartbeat.LeaseUntilLT(now),       // expired, can grab
				pluginclusterheartbeat.LeaseHolder(holderID),    // we hold it, renew
			),
		).
		SetLeaseHolder(holderID).
		SetLeaseUntil(leaseUntil).
		SetLastSeenAt(now).
		Save(ctx)
	if err != nil {
		return false, fmt.Errorf("try acquire lease %s: %w", clusterID, err)
	}
	return n > 0, nil
}

func (r *clusterHeartbeatRepo) ListActive(ctx context.Context, staleAfter time.Duration) ([]ClusterHeartbeat, error) {
	cutoff := time.Now().UTC().Add(-staleAfter)
	rows, err := r.client.PluginClusterHeartbeat.Query().
		Where(
			pluginclusterheartbeat.LastSeenAtGTE(cutoff),
			pluginclusterheartbeat.StateNEQ(ClusterStateDecommissioned),
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active clusters: %w", err)
	}
	out := make([]ClusterHeartbeat, len(rows))
	for i, row := range rows {
		out[i] = ClusterHeartbeat{
			ClusterID:  row.ID,
			LastSeenAt: row.LastSeenAt,
		}
	}
	return out, nil
}

func (r *clusterHeartbeatRepo) Decommission(ctx context.Context, clusterID string) error {
	return r.client.PluginClusterHeartbeat.UpdateOneID(clusterID).
		SetState(ClusterStateDecommissioned).
		Exec(ctx)
}

func (r *clusterHeartbeatRepo) IsBootstrapped(ctx context.Context, clusterID string) (bool, error) {
	row, err := r.client.PluginClusterHeartbeat.Get(ctx, clusterID)
	if err != nil {
		if plugin_ent.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("check bootstrapped %s: %w", clusterID, err)
	}
	return row.BootstrappedAt != nil, nil
}

func (r *clusterHeartbeatRepo) MarkBootstrapped(ctx context.Context, clusterID string) error {
	return r.client.PluginClusterHeartbeat.UpdateOneID(clusterID).
		SetBootstrappedAt(time.Now().UTC()).
		Exec(ctx)
}

func (r *clusterHeartbeatRepo) GetBackfillCRC(ctx context.Context, clusterID string) (uint32, error) {
	row, err := r.client.PluginClusterHeartbeat.Get(ctx, clusterID)
	if err != nil {
		if plugin_ent.IsNotFound(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("get backfill CRC %s: %w", clusterID, err)
	}
	return row.BackfillCrc, nil
}

func (r *clusterHeartbeatRepo) UpdateBackfillMeta(ctx context.Context, clusterID string, crc uint32) error {
	return r.client.PluginClusterHeartbeat.UpdateOneID(clusterID).
		SetBackfillCrc(crc).
		SetBootstrappedAt(time.Now().UTC()).
		Exec(ctx)
}
