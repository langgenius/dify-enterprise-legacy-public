package data

import (
	"context"
	"fmt"
	"log/slog"

	"entgo.io/ent/dialect/sql"
	"github.com/langgenius/dify-enterprise/pkg/apis/license"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/enterpriselicense"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type licenseRepo struct {
	data   *Data
	logger *slog.Logger
}

func NewLicenseRepo(data *Data, logger *slog.Logger) biz.LicenseRepo {
	return &licenseRepo{
		data:   data,
		logger: logger,
	}
}

func (l *licenseRepo) FindRaw(ctx context.Context, clusterID string) ([]byte, error) {
	row, err := l.data.enterpriseClient.EnterpriseLicense.Query().
		Where(enterpriselicense.ClusterID(clusterID)).
		First(ctx)
	if err == nil {
		if row.License == nil || *row.License == "" {
			return []byte{}, nil
		}
		return []byte(*row.License), nil
	}
	if !ent.IsNotFound(err) {
		return nil, fmt.Errorf("find license: %w", err)
	}

	// Legacy compatibility: backfill records with NULL cluster_id that belong to this cluster.
	// This path is only hit once per cluster during migration from the old single-cluster schema.
	legacy, err := l.claimLegacy(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	if legacy == nil || legacy.License == nil || *legacy.License == "" {
		return []byte{}, nil
	}
	return []byte(*legacy.License), nil
}

func (l *licenseRepo) Update(ctx context.Context, clusterID string, data []byte) error {
	found, err := l.updateExisting(ctx, clusterID, data)
	if err != nil {
		return err
	}
	if found {
		return nil
	}

	// No row for this cluster yet — try to claim a legacy row first.
	legacy, err := l.claimLegacy(ctx, clusterID)
	if err != nil {
		return err
	}
	if legacy != nil {
		return l.updateByID(ctx, legacy.ID, data)
	}

	// No legacy row either — create a new one with the next available ID.
	return l.create(ctx, clusterID, data)
}

func (l *licenseRepo) updateExisting(ctx context.Context, clusterID string, data []byte) (bool, error) {
	row, err := l.data.enterpriseClient.EnterpriseLicense.Query().
		Where(enterpriselicense.ClusterID(clusterID)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("find license for update: %w", err)
	}
	if row.License != nil && *row.License == string(data) {
		return true, nil
	}
	if err := l.updateByID(ctx, row.ID, data); err != nil {
		return true, err
	}
	return true, nil
}

func (l *licenseRepo) updateByID(ctx context.Context, id int, data []byte) error {
	if err := l.data.enterpriseClient.EnterpriseLicense.UpdateOneID(id).
		SetLicense(string(data)).
		Exec(ctx); err != nil {
		return fmt.Errorf("update license %d: %w", id, err)
	}
	return nil
}

func (l *licenseRepo) create(ctx context.Context, clusterID string, data []byte) error {
	nextID, err := l.nextID(ctx)
	if err != nil {
		return err
	}
	_, err = l.data.enterpriseClient.EnterpriseLicense.Create().
		SetID(nextID).
		SetClusterID(clusterID).
		SetLicense(string(data)).
		Save(ctx)
	if err == nil {
		return nil
	}
	if !ent.IsConstraintError(err) {
		return fmt.Errorf("create license: %w", err)
	}

	found, updateErr := l.updateExisting(ctx, clusterID, data)
	if updateErr != nil {
		return updateErr
	}
	if found {
		return nil
	}
	return fmt.Errorf("create license: %w", err)
}

func (l *licenseRepo) nextID(ctx context.Context) (int, error) {
	row, err := l.data.enterpriseClient.EnterpriseLicense.Query().
		Order(enterpriselicense.ByID(sql.OrderDesc())).
		First(ctx)
	if ent.IsNotFound(err) {
		return 1, nil
	}
	if err != nil {
		return 0, fmt.Errorf("query max license id: %w", err)
	}
	return row.ID + 1, nil
}

// claimLegacy finds a legacy row (NULL cluster_id) whose offline code contains this clusterID,
// and atomically sets its cluster_id column so it becomes owned by this cluster.
// Returns nil if no matching legacy row exists.
func (l *licenseRepo) claimLegacy(ctx context.Context, clusterID string) (*ent.EnterpriseLicense, error) {
	rows, err := l.data.enterpriseClient.EnterpriseLicense.Query().
		Where(enterpriselicense.ClusterIDIsNil()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query legacy licenses: %w", err)
	}
	for _, row := range rows {
		if row.License == nil || *row.License == "" {
			continue
		}
		parsed, parseErr := clusterIDFromOfflineCode(*row.License)
		if parseErr != nil {
			l.logger.Warn("legacy license record parse failed", "license_id", row.ID, "error", parseErr)
			continue
		}
		if parsed != clusterID {
			continue
		}
		updated, err := l.data.enterpriseClient.EnterpriseLicense.Update().
			Where(enterpriselicense.ID(row.ID), enterpriselicense.ClusterIDIsNil()).
			SetClusterID(clusterID).
			Save(ctx)
		if err != nil {
			return nil, fmt.Errorf("claim legacy license %d: %w", row.ID, err)
		}
		if updated == 0 {
			continue
		}
		return row, nil
	}
	return nil, nil
}

func clusterIDFromOfflineCode(raw string) (string, error) {
	oc, _, err := license.StringToOfflineCode(raw)
	if err != nil {
		return "", err
	}
	return oc.License.ClusterID, nil
}
