package dr

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	plugin_ent "github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/pluginclusterobserved"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/plugindesiredstate"
)

// InsertStateInput holds fields required to create a new desired state row.
type InsertStateInput struct {
	InstanceName string
	PluginUID    string
	PluginID     string
	DisplayName  string
	Builder      string
}

// BackfillStateInput extends InsertStateInput with an optional ImageRef for batch backfill.
type BackfillStateInput struct {
	InsertStateInput
	ImageRef *string
}

// DesiredStateRepo provides a closed write API for plugin_desired_states.
// No generic Update method is exposed — each semantic change is a separate method
// so that the version-guard hook can enforce generation increments.
type DesiredStateRepo interface {
	data.AttachableTransactionalRepository[DesiredStateRepo]
	Insert(ctx context.Context, input InsertStateInput) error
	Get(ctx context.Context, instanceName string) (*DesiredState, error)
	GetLive(ctx context.Context, instanceName string) (*DesiredState, error)
	SetImageRef(ctx context.Context, instanceName string, imageRef string) error
	TouchRestart(ctx context.Context, instanceName string) error
	SoftDelete(ctx context.Context, instanceName string) error
	SoftDeleteByPluginUID(ctx context.Context, pluginUID string) (int, error)
	Revive(ctx context.Context, instanceName string) error
	// ListRecentChanges returns summaries using a composite cursor
	// (afterTS, afterID). When afterID is empty, it scans from afterTS
	// (inclusive). When afterID is set, it returns rows strictly after
	// (afterTS, afterID) in (updated_at, id) order.
	ListRecentChanges(ctx context.Context, afterTS time.Time, afterID string, limit int) ([]DesiredStateSummary, error)
	// ListPendingChanges returns rows needed by full reconcile for a
	// specific cluster. It pushes down observed-generation filtering so already
	// synced rows are skipped in SQL.
	ListPendingChanges(ctx context.Context, clusterID string, afterTS time.Time, afterID string, limit int) ([]DesiredStateSummary, error)
	ListDeletedOlderThan(ctx context.Context, cutoff time.Time, afterTS *time.Time, afterID string, limit int) ([]DesiredStateSummary, error)
	DeleteOrphanPending(ctx context.Context, cutoff time.Time) (int, error)
	HardDelete(ctx context.Context, instanceName string) error
	// BackfillUpsert inserts a desired state row for an existing CR. If the row
	// already exists it validates compatibility and fills gaps (e.g. sets image_ref
	// if the existing row lacks one).
	BackfillUpsert(ctx context.Context, input InsertStateInput, imageRef *string) error
	// BackfillUpsertBatch bulk-inserts state rows (ignoring conflicts), then
	// validates and gap-fills any pre-existing rows.
	// BackfillUpsertBatch bulk-inserts state rows (ignoring conflicts), then
	// validates and gap-fills any pre-existing rows. Returns the number of
	// rows skipped due to plugin_uid/plugin_id mismatch (stale rows from a
	// previous DR cycle). Mismatched rows are logged and skipped rather than
	// failing the entire batch.
	BackfillUpsertBatch(ctx context.Context, inputs []BackfillStateInput) (mismatchCount int, err error)
}

type desiredStateRepo struct {
	tx     data.Transaction
	client *plugin_ent.Client
}

// Begin implements DesiredStateRepo.
func (r *desiredStateRepo) Begin(ctx context.Context) (data.TransactionalRepository[DesiredStateRepo], error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	return &desiredStateRepo{client: tx.Client(), tx: tx}, nil
}

// Unwrap implements DesiredStateRepo.
func (r *desiredStateRepo) Unwrap() DesiredStateRepo {
	return r
}

func (r *desiredStateRepo) GetTx() data.Transaction {
	return r.tx
}

func NewDesiredStateRepo(client *plugin_ent.Client) DesiredStateRepo {
	return &desiredStateRepo{client: client}
}

func (r *desiredStateRepo) AttachTx(tx data.Transaction) (data.AttachableTransactionalRepository[DesiredStateRepo], error) {
	client, ok := tx.(*plugin_ent.Tx)
	if !ok {
		return nil, fmt.Errorf("transaction is not a plugin_ent.Tx")
	}
	return &desiredStateRepo{client: client.Client(), tx: tx}, nil
}

func (r *desiredStateRepo) Insert(ctx context.Context, input InsertStateInput) error {
	return r.client.PluginDesiredState.Create().
		SetID(input.InstanceName).
		SetPluginUID(input.PluginUID).
		SetPluginID(input.PluginID).
		SetDisplayName(input.DisplayName).
		SetBuilder(input.Builder).
		SetGeneration(1).
		Exec(ctx)
}

func (r *desiredStateRepo) Get(ctx context.Context, instanceName string) (*DesiredState, error) {
	row, err := r.client.PluginDesiredState.Get(ctx, instanceName)
	if err != nil {
		if plugin_ent.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("get desired state %s: %w", instanceName, err)
	}
	return toDesiredState(row), nil
}

// GetLive re-reads the row for fencing checks (e.g. verifying a soft-deleted
// row wasn't revived before deleting its CRD). Currently delegates to Get
// because ent has no caching layer. If a read-through cache is ever added,
// this must bypass it and query the database directly.
func (r *desiredStateRepo) GetLive(ctx context.Context, instanceName string) (*DesiredState, error) {
	return r.Get(ctx, instanceName)
}

func (r *desiredStateRepo) SetImageRef(ctx context.Context, instanceName string, imageRef string) error {
	if err := r.client.PluginDesiredState.UpdateOneID(instanceName).
		SetImageRef(imageRef).
		AddGeneration(1).
		Exec(ctx); err != nil {
		return fmt.Errorf("set image ref %s: %w", instanceName, err)
	}
	return nil
}

func (r *desiredStateRepo) TouchRestart(ctx context.Context, instanceName string) error {
	nonce := uuid.New().String()
	if err := r.client.PluginDesiredState.UpdateOneID(instanceName).
		SetRestartNonce(nonce).
		AddGeneration(1).
		Exec(ctx); err != nil {
		return fmt.Errorf("touch restart %s: %w", instanceName, err)
	}
	return nil
}

func (r *desiredStateRepo) SoftDelete(ctx context.Context, instanceName string) error {
	if err := r.client.PluginDesiredState.UpdateOneID(instanceName).
		SetDeletedAt(time.Now().UTC()).
		AddGeneration(1).
		Exec(ctx); err != nil {
		if plugin_ent.IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("soft delete %s: %w", instanceName, err)
	}
	return nil
}

func (r *desiredStateRepo) SoftDeleteByPluginUID(ctx context.Context, pluginUID string) (int, error) {
	n, err := r.client.PluginDesiredState.Update().
		Where(
			plugindesiredstate.PluginUID(pluginUID),
			plugindesiredstate.DeletedAtIsNil(),
		).
		SetDeletedAt(time.Now().UTC()).
		AddGeneration(1).
		Save(ctx)
	if err != nil {
		return 0, fmt.Errorf("soft delete by plugin_uid %s: %w", pluginUID, err)
	}
	return n, nil
}

func (r *desiredStateRepo) Revive(ctx context.Context, instanceName string) error {
	if err := r.client.PluginDesiredState.UpdateOneID(instanceName).
		ClearDeletedAt().
		AddGeneration(1).
		Exec(ctx); err != nil {
		return fmt.Errorf("revive %s: %w", instanceName, err)
	}
	return nil
}

// ListRecentChanges returns lightweight summaries using a composite cursor
// (afterTS, afterID). When afterID is empty it uses updated_at >= afterTS
// (initial scan). When afterID is set it uses the strict composite condition
// (updated_at > afterTS) OR (updated_at = afterTS AND id > afterID) so
// pagination never revisits the same row.
func (r *desiredStateRepo) ListRecentChanges(ctx context.Context, afterTS time.Time, afterID string, limit int) ([]DesiredStateSummary, error) {
	q := r.client.PluginDesiredState.Query()
	if afterID != "" {
		q = q.Where(
			plugindesiredstate.Or(
				plugindesiredstate.UpdatedAtGT(afterTS),
				plugindesiredstate.And(
					plugindesiredstate.UpdatedAtEQ(afterTS),
					plugindesiredstate.IDGT(afterID),
				),
			),
		)
	} else {
		q = q.Where(plugindesiredstate.UpdatedAtGTE(afterTS))
	}
	rows, err := q.
		Order(plugindesiredstate.ByUpdatedAt(), plugindesiredstate.ByID()).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list recent changes: %w", err)
	}
	return toDesiredStateSummaries(rows), nil
}

// ListPendingChanges is like ListRecentChanges but excludes rows already
// observed at the same-or-newer generation by the given cluster.
// Soft-deleted rows are always returned for cleanup.
func (r *desiredStateRepo) ListPendingChanges(ctx context.Context, clusterID string, afterTS time.Time, afterID string, limit int) ([]DesiredStateSummary, error) {
	q := r.client.PluginDesiredState.Query()
	if afterID != "" {
		q = q.Where(
			plugindesiredstate.Or(
				plugindesiredstate.UpdatedAtGT(afterTS),
				plugindesiredstate.And(
					plugindesiredstate.UpdatedAtEQ(afterTS),
					plugindesiredstate.IDGT(afterID),
				),
			),
		)
	} else {
		q = q.Where(plugindesiredstate.UpdatedAtGTE(afterTS))
	}

	q = q.Where(func(s *sql.Selector) {
		o := sql.Table(pluginclusterobserved.Table)
		s.Where(
			sql.Or(
				sql.NotNull(s.C(plugindesiredstate.FieldDeletedAt)),
				sql.NotExists(
					sql.Select(o.C(pluginclusterobserved.FieldID)).
						From(o).
						Where(
							sql.And(
								sql.EQ(o.C(pluginclusterobserved.FieldClusterID), clusterID),
								sql.ColumnsEQ(o.C(pluginclusterobserved.FieldInstanceName), s.C(plugindesiredstate.FieldID)),
								sql.ColumnsGTE(o.C(pluginclusterobserved.FieldObservedGeneration), s.C(plugindesiredstate.FieldGeneration)),
							),
						),
				),
			),
		)
	})

	rows, err := q.
		Order(plugindesiredstate.ByUpdatedAt(), plugindesiredstate.ByID()).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list pending changes: %w", err)
	}
	return toDesiredStateSummaries(rows), nil
}

func (r *desiredStateRepo) ListDeletedOlderThan(ctx context.Context, cutoff time.Time, afterTS *time.Time, afterID string, limit int) ([]DesiredStateSummary, error) {
	q := r.client.PluginDesiredState.Query().
		Where(
			plugindesiredstate.DeletedAtNotNil(),
			plugindesiredstate.DeletedAtLT(cutoff),
		)

	// Apply cursor-based pagination when a cursor is provided.
	if afterTS != nil {
		q = q.Where(
			plugindesiredstate.Or(
				plugindesiredstate.DeletedAtGT(*afterTS),
				plugindesiredstate.And(
					plugindesiredstate.DeletedAtEQ(*afterTS),
					plugindesiredstate.IDGT(afterID),
				),
			),
		)
	}

	rows, err := q.
		Order(plugindesiredstate.ByDeletedAt(), plugindesiredstate.ByID()).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list deleted older than: %w", err)
	}
	return toDesiredStateSummaries(rows), nil
}

// DeleteOrphanPending hard-deletes rows where image_ref is NULL and
// created_at < cutoff (launch crashed, never built).
func (r *desiredStateRepo) DeleteOrphanPending(ctx context.Context, cutoff time.Time) (int, error) {
	n, err := r.client.PluginDesiredState.Delete().
		Where(
			plugindesiredstate.ImageRefIsNil(),
			plugindesiredstate.DeletedAtIsNil(),
			plugindesiredstate.CreatedAtLT(cutoff),
		).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete orphan pending: %w", err)
	}
	return n, nil
}

func (r *desiredStateRepo) HardDelete(ctx context.Context, instanceName string) error {
	_, err := r.client.PluginDesiredState.Delete().
		Where(plugindesiredstate.ID(instanceName)).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("hard delete state %s: %w", instanceName, err)
	}
	return nil
}

func (r *desiredStateRepo) BackfillUpsert(ctx context.Context, input InsertStateInput, imageRef *string) error {
	// Try create first.
	create := r.client.PluginDesiredState.Create().
		SetID(input.InstanceName).
		SetPluginUID(input.PluginUID).
		SetPluginID(input.PluginID).
		SetDisplayName(input.DisplayName).
		SetBuilder(input.Builder).
		SetGeneration(1)
	if imageRef != nil {
		create = create.SetImageRef(*imageRef)
	}
	err := create.Exec(ctx)
	if err == nil {
		return nil
	}

	var ce *plugin_ent.ConstraintError
	if !errors.As(err, &ce) {
		return fmt.Errorf("backfill upsert %s: %w", input.InstanceName, err)
	}

	// Row exists — validate compatibility and gap-fill.
	existing, err := r.client.PluginDesiredState.Get(ctx, input.InstanceName)
	if err != nil {
		return fmt.Errorf("backfill upsert get %s: %w", input.InstanceName, err)
	}

	if existing.PluginUID != input.PluginUID {
		return fmt.Errorf("backfill upsert %s: plugin_uid mismatch: existing=%s new=%s",
			input.InstanceName, existing.PluginUID, input.PluginUID)
	}
	if existing.PluginID != input.PluginID {
		return fmt.Errorf("backfill upsert %s: plugin_id mismatch: existing=%s new=%s",
			input.InstanceName, existing.PluginID, input.PluginID)
	}

	// Gap-fill: set image_ref if the existing row lacks one and we have one.
	if (existing.ImageRef == nil || *existing.ImageRef == "") && imageRef != nil {
		if err := r.client.PluginDesiredState.UpdateOneID(input.InstanceName).
			SetImageRef(*imageRef).
			AddGeneration(1).
			Exec(ctx); err != nil {
			return fmt.Errorf("backfill upsert gap-fill %s: %w", input.InstanceName, err)
		}
	}

	return nil
}

func (r *desiredStateRepo) BackfillUpsertBatch(ctx context.Context, inputs []BackfillStateInput) (int, error) {
	if len(inputs) == 0 {
		return 0, nil
	}

	// Step 1: bulk insert, ignoring conflicts.
	builders := make([]*plugin_ent.PluginDesiredStateCreate, len(inputs))
	for i, in := range inputs {
		b := r.client.PluginDesiredState.Create().
			SetID(in.InstanceName).
			SetPluginUID(in.PluginUID).
			SetPluginID(in.PluginID).
			SetDisplayName(in.DisplayName).
			SetBuilder(in.Builder).
			SetGeneration(1)
		if in.ImageRef != nil {
			b = b.SetImageRef(*in.ImageRef)
		}
		builders[i] = b
	}
	if err := r.client.PluginDesiredState.CreateBulk(builders...).
		OnConflictColumns(plugindesiredstate.FieldID).
		Ignore().
		Exec(ctx); err != nil {
		return 0, fmt.Errorf("backfill batch insert: %w", err)
	}

	// Step 2: query back all IDs in this batch to find pre-existing rows
	// that need validation and gap-fill.
	ids := make([]string, len(inputs))
	inputMap := make(map[string]BackfillStateInput, len(inputs))
	for i, in := range inputs {
		ids[i] = in.InstanceName
		inputMap[in.InstanceName] = in
	}
	existing, err := r.client.PluginDesiredState.Query().
		Where(plugindesiredstate.IDIn(ids...)).
		All(ctx)
	if err != nil {
		return 0, fmt.Errorf("backfill batch query existing: %w", err)
	}

	var mismatched int
	for _, row := range existing {
		in := inputMap[row.ID]
		// Validate compatibility — skip stale rows instead of failing the batch.
		if row.PluginUID != in.PluginUID || row.PluginID != in.PluginID {
			slog.Warn("backfill: skipping instance with mismatched identity",
				"instance", row.ID,
				"existing_plugin_uid", row.PluginUID,
				"cr_plugin_uid", in.PluginUID,
				"existing_plugin_id", row.PluginID,
				"cr_plugin_id", in.PluginID,
			)
			mismatched++
			continue
		}
		// Gap-fill image_ref.
		if (row.ImageRef == nil || *row.ImageRef == "") && in.ImageRef != nil {
			if err := r.client.PluginDesiredState.UpdateOneID(row.ID).
				SetImageRef(*in.ImageRef).
				AddGeneration(1).
				Exec(ctx); err != nil {
				return mismatched, fmt.Errorf("backfill batch gap-fill %s: %w", row.ID, err)
			}
		}
	}

	return mismatched, nil
}

func toDesiredState(row *plugin_ent.PluginDesiredState) *DesiredState {
	return &DesiredState{
		InstanceName: row.ID,
		PluginUID:    row.PluginUID,
		PluginID:     row.PluginID,
		DisplayName:  row.DisplayName,
		Builder:      row.Builder,
		ImageRef:     row.ImageRef,
		RestartNonce: row.RestartNonce,
		Generation:   row.Generation,
		DeletedAt:    row.DeletedAt,
		UpdatedAt:    row.UpdatedAt,
	}
}

func toDesiredStateSummaries(rows []*plugin_ent.PluginDesiredState) []DesiredStateSummary {
	out := make([]DesiredStateSummary, len(rows))
	for i, row := range rows {
		out[i] = DesiredStateSummary{
			InstanceName: row.ID,
			Generation:   row.Generation,
			DeletedAt:    row.DeletedAt,
			UpdatedAt:    row.UpdatedAt,
		}
	}
	return out
}
