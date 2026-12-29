package dr

import (
	"context"
	"errors"
	"fmt"
	"time"

	plugin_ent "github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/pluginclusterheartbeat"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/pluginclusterobserved"
)

// ObservedStatus constants for the last_status field.
const (
	ObservedStatusPending    = "pending"
	ObservedStatusSynced     = "synced"
	ObservedStatusError      = "error"
	ObservedStatusDeadLetter = "dead_letter"
)

// ClusterObservedUpsert holds the fields for upserting an observed row.
type ClusterObservedUpsert struct {
	ClusterID               string
	InstanceName            string
	ObservedGeneration      int64
	ObservedConfigVer       int64
	LastAttemptedGeneration int64
	LastStatus              string
	LastError               string
	AttemptCount            int
}

// ClusterObservedRepo provides access to plugin_cluster_observed.
type ClusterObservedRepo interface {
	Get(ctx context.Context, clusterID, instanceName string) (*ClusterObserved, error)
	// Upsert creates or updates the observed record. On update, observed_generation
	// and observed_config_ver are only advanced forward (GREATEST semantics).
	Upsert(ctx context.Context, u ClusterObservedUpsert) error
	// AllClustersApplied returns true if every active cluster has observed_generation
	// >= the given generation and last_status = 'synced'.
	AllClustersApplied(ctx context.Context, instanceName string, generation int64, staleAfter time.Duration) (bool, error)
	// CountByInstance returns the number of observed records across all clusters
	// for the given instance. Used by GC to verify all clusters have cleaned up
	// before hard-deleting state rows.
	CountByInstance(ctx context.Context, instanceName string) (int, error)
	DeleteByInstance(ctx context.Context, instanceName string) (int, error)
	DeleteByCluster(ctx context.Context, clusterID string) (int, error)
	DeleteByClusterAndInstance(ctx context.Context, clusterID, instanceName string) (int, error)
}

type clusterObservedRepo struct {
	client *plugin_ent.Client
}

func NewClusterObservedRepo(client *plugin_ent.Client) ClusterObservedRepo {
	return &clusterObservedRepo{client: client}
}

func (r *clusterObservedRepo) Get(ctx context.Context, clusterID, instanceName string) (*ClusterObserved, error) {
	row, err := r.client.PluginClusterObserved.Query().
		Where(
			pluginclusterobserved.ClusterID(clusterID),
			pluginclusterobserved.InstanceName(instanceName),
		).
		First(ctx)
	if err != nil {
		if plugin_ent.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("get observed %s/%s: %w", clusterID, instanceName, err)
	}
	return toClusterObserved(row), nil
}

func (r *clusterObservedRepo) Upsert(ctx context.Context, u ClusterObservedUpsert) error {
	now := time.Now().UTC()

	// Try create first. If the row already exists, a ConstraintError is
	// returned and we fall through to the update path. This avoids the
	// TOCTOU race of Get-then-Create.
	err := r.client.PluginClusterObserved.Create().
		SetClusterID(u.ClusterID).
		SetInstanceName(u.InstanceName).
		SetObservedGeneration(u.ObservedGeneration).
		SetObservedConfigVer(u.ObservedConfigVer).
		SetLastAttemptedGeneration(u.LastAttemptedGeneration).
		SetLastStatus(u.LastStatus).
		SetLastError(u.LastError).
		SetAttemptCount(u.AttemptCount).
		SetLastAppliedAt(now).
		Exec(ctx)
	if err == nil {
		return nil
	}
	var ce *plugin_ent.ConstraintError
	if !errors.As(err, &ce) {
		return fmt.Errorf("create observed %s/%s: %w", u.ClusterID, u.InstanceName, err)
	}

	// Row exists — re-read to get existing versions for GREATEST guard.
	existing, err := r.Get(ctx, u.ClusterID, u.InstanceName)
	if err != nil {
		return err
	}
	if existing == nil {
		// Concurrently deleted between Create and Get — retry the create.
		return r.client.PluginClusterObserved.Create().
			SetClusterID(u.ClusterID).
			SetInstanceName(u.InstanceName).
			SetObservedGeneration(u.ObservedGeneration).
			SetObservedConfigVer(u.ObservedConfigVer).
			SetLastAttemptedGeneration(u.LastAttemptedGeneration).
			SetLastStatus(u.LastStatus).
			SetLastError(u.LastError).
			SetAttemptCount(u.AttemptCount).
			SetLastAppliedAt(now).
			Exec(ctx)
	}

	// Update with GREATEST guard: only advance observed versions forward.
	obsGen := max(existing.ObservedGeneration, u.ObservedGeneration)
	obsConfig := max(existing.ObservedConfigVer, u.ObservedConfigVer)
	attemptedGen := max(existing.LastAttemptedGeneration, u.LastAttemptedGeneration)

	return r.client.PluginClusterObserved.UpdateOneID(existing.ID).
		SetObservedGeneration(obsGen).
		SetObservedConfigVer(obsConfig).
		SetLastAttemptedGeneration(attemptedGen).
		SetLastStatus(u.LastStatus).
		SetLastError(u.LastError).
		SetAttemptCount(u.AttemptCount).
		SetLastAppliedAt(now).
		Exec(ctx)
}

// AllClustersApplied checks if every active cluster (heartbeat within staleAfter)
// has synced this instance at the given generation.
func (r *clusterObservedRepo) AllClustersApplied(ctx context.Context, instanceName string, generation int64, staleAfter time.Duration) (bool, error) {
	cutoff := time.Now().UTC().Add(-staleAfter)

	// Get all active clusters from heartbeat.
	activeHeartbeats, err := r.client.PluginClusterHeartbeat.Query().
		Where(
			pluginclusterheartbeat.LastSeenAtGTE(cutoff),
			pluginclusterheartbeat.StateNEQ(ClusterStateDecommissioned),
		).
		All(ctx)
	if err != nil {
		return false, fmt.Errorf("query active clusters: %w", err)
	}
	if len(activeHeartbeats) == 0 {
		return true, nil // no active clusters
	}

	// Check each active cluster's observed state.
	for _, hb := range activeHeartbeats {
		observed, err := r.Get(ctx, hb.ID, instanceName)
		if err != nil {
			return false, err
		}
		if observed == nil {
			return false, nil // cluster has no record for this instance
		}
		if observed.ObservedGeneration < generation {
			return false, nil
		}
		if observed.LastStatus != ObservedStatusSynced {
			return false, nil
		}
	}
	return true, nil
}

func (r *clusterObservedRepo) CountByInstance(ctx context.Context, instanceName string) (int, error) {
	n, err := r.client.PluginClusterObserved.Query().
		Where(pluginclusterobserved.InstanceName(instanceName)).
		Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("count observed by instance %s: %w", instanceName, err)
	}
	return n, nil
}

func (r *clusterObservedRepo) DeleteByInstance(ctx context.Context, instanceName string) (int, error) {
	n, err := r.client.PluginClusterObserved.Delete().
		Where(pluginclusterobserved.InstanceName(instanceName)).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete observed by instance %s: %w", instanceName, err)
	}
	return n, nil
}

func (r *clusterObservedRepo) DeleteByCluster(ctx context.Context, clusterID string) (int, error) {
	n, err := r.client.PluginClusterObserved.Delete().
		Where(pluginclusterobserved.ClusterID(clusterID)).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete observed by cluster %s: %w", clusterID, err)
	}
	return n, nil
}

func (r *clusterObservedRepo) DeleteByClusterAndInstance(ctx context.Context, clusterID, instanceName string) (int, error) {
	n, err := r.client.PluginClusterObserved.Delete().
		Where(
			pluginclusterobserved.ClusterID(clusterID),
			pluginclusterobserved.InstanceName(instanceName),
		).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete observed %s/%s: %w", clusterID, instanceName, err)
	}
	return n, nil
}

func toClusterObserved(row *plugin_ent.PluginClusterObserved) *ClusterObserved {
	return &ClusterObserved{
		ID:                      row.ID,
		ClusterID:               row.ClusterID,
		InstanceName:            row.InstanceName,
		ObservedGeneration:      row.ObservedGeneration,
		ObservedConfigVer:       row.ObservedConfigVer,
		LastAttemptedGeneration: row.LastAttemptedGeneration,
		LastStatus:              row.LastStatus,
		AttemptCount:            row.AttemptCount,
	}
}
