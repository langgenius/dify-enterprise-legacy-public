package dr

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/data"
	plugin_ent "github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/plugindesiredconfig"
)

// ErrCASConflict indicates a compare-and-swap version mismatch on config update.
var ErrCASConflict = errors.New("CAS conflict")

// ConfigBatchInput holds fields for a single row in CreateIfAbsentBatch.
type ConfigBatchInput struct {
	InstanceName string
	PluginUID    string
	EnvJSON      string
	ResourceJSON string
	Replica      int
}

// DesiredConfigRepo provides a closed write API for plugin_desired_configs.
type DesiredConfigRepo interface {
	data.AttachableTransactionalRepository[DesiredConfigRepo]
	Create(ctx context.Context, instanceName string, pluginUID string) error
	Get(ctx context.Context, instanceName string) (*DesiredConfig, error)
	CASUpdate(ctx context.Context, instanceName string, expectedVersion int64, envJSON, resourceJSON string, replica int) error
	SoftDelete(ctx context.Context, instanceName string) error
	SoftDeleteByPluginUID(ctx context.Context, pluginUID string) (int, error)
	HardDelete(ctx context.Context, instanceName string) error
	// ListRecentUpdated returns configs using a composite cursor (afterTS, afterID).
	// When afterID is empty, scans from afterTS (inclusive). When set, returns rows
	// strictly after (afterTS, afterID) in (updated_at, id) order.
	ListRecentUpdated(ctx context.Context, afterTS time.Time, afterID string, limit int) ([]DesiredConfigSummary, error)
	// CreateIfAbsent creates a config row with env, resource, and replica values.
	// If the row already exists (ConstraintError), it returns nil — existing config wins.
	CreateIfAbsent(ctx context.Context, instanceName, pluginUID, envJSON, resourceJSON string, replica int) error
	// CreateIfAbsentBatch bulk-inserts config rows, ignoring conflicts.
	CreateIfAbsentBatch(ctx context.Context, inputs []ConfigBatchInput) error
}

type desiredConfigRepo struct {
	tx     data.Transaction
	client *plugin_ent.Client
}

// Begin implements DesiredConfigRepo.
func (r *desiredConfigRepo) Begin(ctx context.Context) (data.TransactionalRepository[DesiredConfigRepo], error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	return &desiredConfigRepo{client: tx.Client(), tx: tx}, nil
}

// Unwrap implements DesiredConfigRepo.
func (r *desiredConfigRepo) Unwrap() DesiredConfigRepo {
	return r
}

func (r *desiredConfigRepo) AttachTx(tx data.Transaction) (data.AttachableTransactionalRepository[DesiredConfigRepo], error) {
	client, ok := tx.(*plugin_ent.Tx)
	if !ok {
		return nil, fmt.Errorf("transaction is not a plugin_ent.Tx")
	}

	return &desiredConfigRepo{client: client.Client(), tx: tx}, nil
}

func (r *desiredConfigRepo) GetTx() data.Transaction {
	return r.tx
}

func NewDesiredConfigRepo(client *plugin_ent.Client) DesiredConfigRepo {
	return &desiredConfigRepo{client: client}
}

func (r *desiredConfigRepo) Create(ctx context.Context, instanceName string, pluginUID string) error {
	return r.client.PluginDesiredConfig.Create().
		SetID(instanceName).
		SetPluginUID(pluginUID).
		SetConfigVersion(1).
		Exec(ctx)
}

func (r *desiredConfigRepo) Get(ctx context.Context, instanceName string) (*DesiredConfig, error) {
	row, err := r.client.PluginDesiredConfig.Get(ctx, instanceName)
	if err != nil {
		if plugin_ent.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("get desired config %s: %w", instanceName, err)
	}
	return toDesiredConfig(row), nil
}

// CASUpdate performs a compare-and-swap update on the config.
// Only succeeds if the current config_version matches expectedVersion.
func (r *desiredConfigRepo) CASUpdate(ctx context.Context, instanceName string, expectedVersion int64, envJSON, resourceJSON string, replica int) error {
	n, err := r.client.PluginDesiredConfig.Update().
		Where(
			plugindesiredconfig.ID(instanceName),
			plugindesiredconfig.ConfigVersion(expectedVersion),
		).
		SetEnvJSON(envJSON).
		SetResourceJSON(resourceJSON).
		SetReplica(replica).
		AddConfigVersion(1).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("CAS update config %s: %w", instanceName, err)
	}
	if n == 0 {
		return fmt.Errorf("config %s version %d no longer current: %w", instanceName, expectedVersion, ErrCASConflict)
	}
	return nil
}

func (r *desiredConfigRepo) SoftDelete(ctx context.Context, instanceName string) error {
	if err := r.client.PluginDesiredConfig.UpdateOneID(instanceName).
		SetDeletedAt(time.Now().UTC()).
		AddConfigVersion(1).
		Exec(ctx); err != nil {
		if plugin_ent.IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("soft delete config %s: %w", instanceName, err)
	}
	return nil
}

func (r *desiredConfigRepo) SoftDeleteByPluginUID(ctx context.Context, pluginUID string) (int, error) {
	n, err := r.client.PluginDesiredConfig.Update().
		Where(
			plugindesiredconfig.PluginUID(pluginUID),
			plugindesiredconfig.DeletedAtIsNil(),
		).
		SetDeletedAt(time.Now().UTC()).
		AddConfigVersion(1).
		Save(ctx)
	if err != nil {
		return 0, fmt.Errorf("soft delete config by plugin_uid %s: %w", pluginUID, err)
	}
	return n, nil
}

func (r *desiredConfigRepo) HardDelete(ctx context.Context, instanceName string) error {
	_, err := r.client.PluginDesiredConfig.Delete().
		Where(plugindesiredconfig.ID(instanceName)).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("hard delete config %s: %w", instanceName, err)
	}
	return nil
}

func (r *desiredConfigRepo) CreateIfAbsent(ctx context.Context, instanceName, pluginUID, envJSON, resourceJSON string, replica int) error {
	err := r.client.PluginDesiredConfig.Create().
		SetID(instanceName).
		SetPluginUID(pluginUID).
		SetEnvJSON(envJSON).
		SetResourceJSON(resourceJSON).
		SetReplica(replica).
		SetConfigVersion(1).
		Exec(ctx)
	if err == nil {
		return nil
	}
	var ce *plugin_ent.ConstraintError
	if errors.As(err, &ce) {
		return nil // existing config wins
	}
	return fmt.Errorf("create config if absent %s: %w", instanceName, err)
}

func (r *desiredConfigRepo) CreateIfAbsentBatch(ctx context.Context, inputs []ConfigBatchInput) error {
	if len(inputs) == 0 {
		return nil
	}
	builders := make([]*plugin_ent.PluginDesiredConfigCreate, len(inputs))
	for i, in := range inputs {
		builders[i] = r.client.PluginDesiredConfig.Create().
			SetID(in.InstanceName).
			SetPluginUID(in.PluginUID).
			SetEnvJSON(in.EnvJSON).
			SetResourceJSON(in.ResourceJSON).
			SetReplica(in.Replica).
			SetConfigVersion(1)
	}
	return r.client.PluginDesiredConfig.CreateBulk(builders...).
		OnConflictColumns(plugindesiredconfig.FieldID).
		Ignore().
		Exec(ctx)
}

func (r *desiredConfigRepo) ListRecentUpdated(ctx context.Context, afterTS time.Time, afterID string, limit int) ([]DesiredConfigSummary, error) {
	q := r.client.PluginDesiredConfig.Query()
	if afterID != "" {
		q = q.Where(
			plugindesiredconfig.Or(
				plugindesiredconfig.UpdatedAtGT(afterTS),
				plugindesiredconfig.And(
					plugindesiredconfig.UpdatedAtEQ(afterTS),
					plugindesiredconfig.IDGT(afterID),
				),
			),
		)
	} else {
		q = q.Where(plugindesiredconfig.UpdatedAtGTE(afterTS))
	}
	rows, err := q.
		Order(plugindesiredconfig.ByUpdatedAt(), plugindesiredconfig.ByID()).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list recent updated configs: %w", err)
	}
	out := make([]DesiredConfigSummary, len(rows))
	for i, row := range rows {
		out[i] = DesiredConfigSummary{
			InstanceName:  row.ID,
			ConfigVersion: row.ConfigVersion,
			DeletedAt:     row.DeletedAt,
			UpdatedAt:     row.UpdatedAt,
		}
	}
	return out, nil
}

func toDesiredConfig(row *plugin_ent.PluginDesiredConfig) *DesiredConfig {
	return &DesiredConfig{
		InstanceName:  row.ID,
		PluginUID:     row.PluginUID,
		EnvJSON:       row.EnvJSON,
		ResourceJSON:  row.ResourceJSON,
		Replica:       row.Replica,
		ConfigVersion: row.ConfigVersion,
		DeletedAt:     row.DeletedAt,
		UpdatedAt:     row.UpdatedAt,
	}
}
