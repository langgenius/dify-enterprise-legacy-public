package dr

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/langgenius/dify-enterprise/pkg/data"
	plugin_ent "github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/plugininstanceseq"
)

// InstanceSeqRepo allocates unique instance names for plugins.
type InstanceSeqRepo interface {
	data.AttachableTransactionalRepository[InstanceSeqRepo]
	// AllocateInstanceName atomically increments the sequence for the given
	// pluginID and returns the next instance name.
	AllocateInstanceName(ctx context.Context, pluginID string) (instanceName string, seq int64, err error)
	// BackfillEnsureMinSeq ensures the seq for each pluginID is at least the
	// given minimum. Uses GREATEST semantics: never decreases an existing value.
	BackfillEnsureMinSeq(ctx context.Context, seqs map[string]int64) error
}

type instanceSeqRepo struct {
	tx     data.Transaction
	client *plugin_ent.Client
}

// Begin implements InstanceSeqRepo.
func (r *instanceSeqRepo) Begin(ctx context.Context) (data.TransactionalRepository[InstanceSeqRepo], error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	return &instanceSeqRepo{client: tx.Client(), tx: tx}, nil
}

// Unwrap implements InstanceSeqRepo.
func (r *instanceSeqRepo) Unwrap() InstanceSeqRepo {
	return r
}

func NewInstanceSeqRepo(client *plugin_ent.Client) InstanceSeqRepo {
	return &instanceSeqRepo{client: client}
}

func (r *instanceSeqRepo) GetTx() data.Transaction {
	return r.tx
}
func (r *instanceSeqRepo) AttachTx(tx data.Transaction) (data.AttachableTransactionalRepository[InstanceSeqRepo], error) {
	client, ok := tx.(*plugin_ent.Tx)
	if !ok {
		return nil, fmt.Errorf("transaction is not a plugin_ent.Tx")
	}
	return &instanceSeqRepo{client: client.Client(), tx: tx}, nil
}
func (r *instanceSeqRepo) AllocateInstanceName(ctx context.Context, pluginID string) (string, int64, error) {
	// Upsert: insert seq=1 for first install, or atomically increment on conflict.
	// Uses a single INSERT ... ON CONFLICT DO UPDATE statement so a constraint
	// violation never aborts the surrounding PostgreSQL transaction.
	err := r.client.PluginInstanceSeq.Create().
		SetID(pluginID).
		SetLastSeq(1).
		OnConflictColumns(plugininstanceseq.FieldID).
		AddLastSeq(1).
		Exec(ctx)
	if err != nil {
		return "", 0, fmt.Errorf("upsert seq for %s: %w", pluginID, err)
	}

	// Read back the current value (upsert Exec doesn't return it).
	row, err := r.client.PluginInstanceSeq.Get(ctx, pluginID)
	if err != nil {
		return "", 0, fmt.Errorf("read seq for %s: %w", pluginID, err)
	}

	return formatInstanceName(pluginID, row.LastSeq), row.LastSeq, nil
}

// seqBackfillBatchSize is the maximum number of pluginIDs per upsert statement.
const seqBackfillBatchSize = 1000

func (r *instanceSeqRepo) BackfillEnsureMinSeq(ctx context.Context, seqs map[string]int64) error {
	// Collect into a slice for batching.
	type entry struct {
		pluginID string
		minSeq   int64
	}
	entries := make([]entry, 0, len(seqs))
	for id, seq := range seqs {
		entries = append(entries, entry{id, seq})
	}

	for lo := 0; lo < len(entries); lo += seqBackfillBatchSize {
		hi := min(lo+seqBackfillBatchSize, len(entries))
		batch := entries[lo:hi]

		builders := make([]*plugin_ent.PluginInstanceSeqCreate, len(batch))
		for i, e := range batch {
			builders[i] = r.client.PluginInstanceSeq.Create().
				SetID(e.pluginID).
				SetLastSeq(e.minSeq)
		}

		// Step 1: ensure rows exist. Existing rows are ignored (idempotent).
		if err := r.client.PluginInstanceSeq.CreateBulk(builders...).
			OnConflictColumns(plugininstanceseq.FieldID).
			Ignore().
			Exec(ctx); err != nil {
			return fmt.Errorf("backfill seq insert batch: %w", err)
		}
	}

	// Step 2: conditional updates by seq group.
	// Pure ORM and cross-dialect: only raises last_seq when current < minSeq.
	byMinSeq := make(map[int64][]string)
	for _, e := range entries {
		byMinSeq[e.minSeq] = append(byMinSeq[e.minSeq], e.pluginID)
	}
	for minSeq, pluginIDs := range byMinSeq {
		for lo := 0; lo < len(pluginIDs); lo += seqBackfillBatchSize {
			hi := min(lo+seqBackfillBatchSize, len(pluginIDs))
			if _, err := r.client.PluginInstanceSeq.Update().
				Where(
					plugininstanceseq.IDIn(pluginIDs[lo:hi]...),
					plugininstanceseq.LastSeqLT(minSeq),
				).
				SetLastSeq(minSeq).
				Save(ctx); err != nil {
				return fmt.Errorf("backfill seq update batch: %w", err)
			}
		}
	}

	return nil
}

func formatInstanceName(pluginID string, seq int64) string {
	if seq <= 1 {
		return pluginID
	}
	return fmt.Sprintf("%s--%d", pluginID, seq)
}

// ParseInstanceSeq extracts the sequence number from an instance name.
// Returns 1 for names without a "--N" suffix.
func ParseInstanceSeq(instanceName, pluginID string) int64 {
	prefix := pluginID + "--"
	if strings.HasPrefix(instanceName, prefix) {
		if n, err := strconv.ParseInt(instanceName[len(prefix):], 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return 1
}
