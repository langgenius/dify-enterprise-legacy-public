package data

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entenvironmentapisetting "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentapisetting"
)

type environmentAPISettingRepo struct {
	client      *enterprise_ent.Client
	transaction basedata.Transaction
}

var _ basedata.AttachableTransactionalRepository[biz.EnvironmentAPISettingTxRepo] = (*environmentAPISettingRepo)(nil)

func NewEnvironmentAPISettingRepo(client basedata.EnterpriseClient) biz.EnvironmentAPISettingRepo {
	return &environmentAPISettingRepo{client: (*enterprise_ent.Client)(client)}
}

func (r *environmentAPISettingRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.EnvironmentAPISettingTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("start environment api setting transaction: %w", err)
	}
	return &environmentAPISettingRepo{client: tx.Client(), transaction: tx}, nil
}

func (r *environmentAPISettingRepo) GetTx() basedata.Transaction {
	return r.transaction
}

func (r *environmentAPISettingRepo) Unwrap() biz.EnvironmentAPISettingTxRepo {
	return r
}

func (r *environmentAPISettingRepo) AttachTx(tx basedata.Transaction) (basedata.AttachableTransactionalRepository[biz.EnvironmentAPISettingTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	return basedata.AttachEntTx(tx, func(entTx *enterprise_ent.Tx) biz.EnvironmentAPISettingTxRepo {
		return &environmentAPISettingRepo{client: entTx.Client(), transaction: entTx}
	})
}

func (r *environmentAPISettingRepo) Get(ctx context.Context, ref biz.DeploymentRef) (*biz.EnvironmentAPISetting, error) {
	row, err := r.client.EnvironmentAPISetting.Query().
		Where(
			entenvironmentapisetting.TenantID(ref.TenantID),
			entenvironmentapisetting.AppID(ref.AppID),
			entenvironmentapisetting.EnvironmentID(ref.EnvironmentID),
		).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrEnvironmentAPISettingNotFound
		}
		return nil, fmt.Errorf("get environment api setting: %w", err)
	}
	return toEnvironmentAPISetting(row), nil
}

func (r *environmentAPISettingRepo) ListByApp(ctx context.Context, tenantID, appID uuid.UUID) ([]*biz.EnvironmentAPISetting, error) {
	rows, err := r.client.EnvironmentAPISetting.Query().
		Where(
			entenvironmentapisetting.TenantID(tenantID),
			entenvironmentapisetting.AppID(appID),
		).
		Order(enterprise_ent.Asc(entenvironmentapisetting.FieldEnvironmentID)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list environment api settings by app: %w", err)
	}
	settings := make([]*biz.EnvironmentAPISetting, 0, len(rows))
	for _, row := range rows {
		settings = append(settings, toEnvironmentAPISetting(row))
	}
	return settings, nil
}

func (r *environmentAPISettingRepo) SetEnabled(
	ctx context.Context,
	ref biz.DeploymentRef,
	enabled bool,
) (*biz.EnvironmentAPISetting, error) {
	now := time.Now().UTC()
	if err := r.client.EnvironmentAPISetting.Create().
		SetTenantID(ref.TenantID).
		SetAppID(ref.AppID).
		SetEnvironmentID(ref.EnvironmentID).
		SetEnabled(enabled).
		SetGeneration(1).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		OnConflictColumns(
			entenvironmentapisetting.FieldTenantID,
			entenvironmentapisetting.FieldAppID,
			entenvironmentapisetting.FieldEnvironmentID,
		).
		SetEnabled(enabled).
		AddGeneration(1).
		SetUpdatedAt(now).
		Exec(ctx); err != nil {
		return nil, fmt.Errorf("set environment api enabled: %w", err)
	}
	return r.Get(ctx, ref)
}

func toEnvironmentAPISetting(row *enterprise_ent.EnvironmentAPISetting) *biz.EnvironmentAPISetting {
	return &biz.EnvironmentAPISetting{
		ID:            row.ID,
		TenantID:      row.TenantID,
		AppID:         row.AppID,
		EnvironmentID: row.EnvironmentID,
		Enabled:       row.Enabled,
		Generation:    row.Generation,
		CreatedAt:     row.CreatedAt.UTC(),
		UpdatedAt:     row.UpdatedAt.UTC(),
	}
}
