package data

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entenvironmentwebappacl "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentwebappacl"
	entenvironmentwebappsetting "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentwebappsetting"
)

type environmentWebAppSettingRepo struct {
	client      *enterprise_ent.Client
	transaction basedata.Transaction
}

var _ basedata.AttachableTransactionalRepository[biz.EnvironmentWebAppSettingTxRepo] = (*environmentWebAppSettingRepo)(nil)

func NewEnvironmentWebAppSettingRepo(enterpriseClient basedata.EnterpriseClient) biz.EnvironmentWebAppSettingRepo {
	return &environmentWebAppSettingRepo{client: (*enterprise_ent.Client)(enterpriseClient)}
}

func (r *environmentWebAppSettingRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.EnvironmentWebAppSettingTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("start environment web app setting transaction: %w", err)
	}
	return &environmentWebAppSettingRepo{client: tx.Client(), transaction: tx}, nil
}

func (r *environmentWebAppSettingRepo) GetTx() basedata.Transaction {
	return r.transaction
}

func (r *environmentWebAppSettingRepo) Unwrap() biz.EnvironmentWebAppSettingTxRepo {
	return r
}

func (r *environmentWebAppSettingRepo) AttachTx(tx basedata.Transaction) (basedata.AttachableTransactionalRepository[biz.EnvironmentWebAppSettingTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	return basedata.AttachEntTx(tx, func(entTx *enterprise_ent.Tx) biz.EnvironmentWebAppSettingTxRepo {
		return &environmentWebAppSettingRepo{client: entTx.Client(), transaction: entTx}
	})
}

// Update updates the existing web app setting and replaces its ACL entries. It never
// creates the row: only CreateDefault mints an app_code, so an absent row means the
// environment was deleted and inserting here would resurrect a routable app_code.
func (r *environmentWebAppSettingRepo) Update(ctx context.Context, p *biz.EnvironmentWebAppSetting) error {
	client := r.client
	existing, err := client.EnvironmentWebAppSetting.Query().
		Where(
			entenvironmentwebappsetting.TenantID(p.TenantID),
			entenvironmentwebappsetting.AppID(p.AppID),
			entenvironmentwebappsetting.EnvironmentID(p.EnvironmentID),
		).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrEnvironmentWebAppSettingNotFound
		}
		return fmt.Errorf("query environment web app setting: %w", err)
	}

	p.ID = existing.ID
	if _, err := client.EnvironmentWebAppSetting.UpdateOneID(existing.ID).
		SetAccessMode(p.Mode).
		SetUpdatedAt(p.UpdatedAt).
		Save(ctx); err != nil {
		return fmt.Errorf("update environment web app setting: %w", err)
	}
	if _, err := client.EnvironmentWebAppACL.Delete().
		Where(entenvironmentwebappacl.WebAppSettingID(p.ID)).
		Exec(ctx); err != nil {
		return fmt.Errorf("delete environment web app ACLs: %w", err)
	}

	for i := range p.Subjects {
		s := &p.Subjects[i]
		s.WebAppSettingID = p.ID
		row, err := client.EnvironmentWebAppACL.Create().
			SetID(s.ID).
			SetWebAppSettingID(p.ID).
			SetSubjectType(s.SubjectType).
			SetSubjectID(s.SubjectID).
			SetCreatedAt(s.CreatedAt).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("create environment web app ACL: %w", err)
		}
		s.ID = row.ID
	}
	return nil
}

func (r *environmentWebAppSettingRepo) CreateDefault(ctx context.Context, p *biz.EnvironmentWebAppSetting) error {
	if _, err := r.client.EnvironmentWebAppSetting.Create().
		SetID(p.ID).
		SetTenantID(p.TenantID).
		SetAppID(p.AppID).
		SetEnvironmentID(p.EnvironmentID).
		SetAppCode(p.AppCode).
		SetEnabled(p.Enabled).
		SetAccessMode(p.Mode).
		SetCreatedAt(p.CreatedAt).
		SetUpdatedAt(p.UpdatedAt).
		Save(ctx); err != nil {
		if enterprise_ent.IsConstraintError(err) {
			_, getErr := r.Get(ctx, biz.DeploymentRef{
				TenantID:      p.TenantID,
				AppID:         p.AppID,
				EnvironmentID: p.EnvironmentID,
			})
			if getErr == nil {
				return biz.ErrEnvironmentWebAppSettingAlreadyExists
			}
			if !errors.Is(getErr, biz.ErrEnvironmentWebAppSettingNotFound) {
				return fmt.Errorf("resolve environment web app setting create conflict: %w", getErr)
			}
		}
		return fmt.Errorf("create default environment web app setting: %w", err)
	}
	return nil
}

func (r *environmentWebAppSettingRepo) Get(ctx context.Context, ref biz.DeploymentRef) (*biz.EnvironmentWebAppSetting, error) {
	client := r.client
	row, err := client.EnvironmentWebAppSetting.Query().
		Where(
			entenvironmentwebappsetting.TenantID(ref.TenantID),
			entenvironmentwebappsetting.AppID(ref.AppID),
			entenvironmentwebappsetting.EnvironmentID(ref.EnvironmentID),
		).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrEnvironmentWebAppSettingNotFound
		}
		return nil, fmt.Errorf("get environment web app setting: %w", err)
	}

	subjects, err := client.EnvironmentWebAppACL.Query().
		Where(entenvironmentwebappacl.WebAppSettingID(row.ID)).
		Order(enterprise_ent.Asc(entenvironmentwebappacl.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list environment web app ACLs: %w", err)
	}
	return toEnvironmentWebAppSetting(row, subjects), nil
}

func (r *environmentWebAppSettingRepo) GetByAppCode(ctx context.Context, appCode string) (*biz.EnvironmentWebAppSetting, error) {
	client := r.client
	row, err := client.EnvironmentWebAppSetting.Query().
		Where(entenvironmentwebappsetting.AppCode(appCode)).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrEnvironmentWebAppSettingNotFound
		}
		return nil, fmt.Errorf("get environment web app setting by app code: %w", err)
	}
	// Only the private mode matches a caller against the ACL; every other mode
	// ignores the subjects, so loading them is a wasted query per request.
	if row.AccessMode != access.ModePrivate {
		return toEnvironmentWebAppSetting(row, nil), nil
	}

	subjects, err := client.EnvironmentWebAppACL.Query().
		Where(entenvironmentwebappacl.WebAppSettingID(row.ID)).
		Order(enterprise_ent.Asc(entenvironmentwebappacl.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list environment web app ACLs by app code and environment: %w", err)
	}
	return toEnvironmentWebAppSetting(row, subjects), nil
}

func (r *environmentWebAppSettingRepo) ListByApp(ctx context.Context, tenantID, appID uuid.UUID) ([]*biz.EnvironmentWebAppSetting, error) {
	client := r.client
	rows, err := client.EnvironmentWebAppSetting.Query().
		Where(
			entenvironmentwebappsetting.TenantID(tenantID),
			entenvironmentwebappsetting.AppID(appID),
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list environment web app settings by app: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	settingIDs := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		settingIDs = append(settingIDs, row.ID)
	}
	subjects, err := client.EnvironmentWebAppACL.Query().
		Where(entenvironmentwebappacl.WebAppSettingIDIn(settingIDs...)).
		Order(enterprise_ent.Asc(entenvironmentwebappacl.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list environment web app ACLs by app: %w", err)
	}

	subjectsBySettingID := make(map[uuid.UUID][]*enterprise_ent.EnvironmentWebAppACL, len(rows))
	for _, subject := range subjects {
		subjectsBySettingID[subject.WebAppSettingID] = append(subjectsBySettingID[subject.WebAppSettingID], subject)
	}
	settings := make([]*biz.EnvironmentWebAppSetting, 0, len(rows))
	for _, row := range rows {
		settings = append(settings, toEnvironmentWebAppSetting(row, subjectsBySettingID[row.ID]))
	}
	return settings, nil
}

func (r *environmentWebAppSettingRepo) SetEnabled(ctx context.Context, ref biz.DeploymentRef, enabled bool) error {
	updated, err := r.client.EnvironmentWebAppSetting.Update().
		Where(
			entenvironmentwebappsetting.TenantID(ref.TenantID),
			entenvironmentwebappsetting.AppID(ref.AppID),
			entenvironmentwebappsetting.EnvironmentID(ref.EnvironmentID),
		).
		SetEnabled(enabled).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("set environment web app enabled: %w", err)
	}
	if updated == 0 {
		return biz.ErrEnvironmentWebAppSettingNotFound
	}
	return nil
}

func (r *environmentWebAppSettingRepo) SetAppCode(ctx context.Context, ref biz.DeploymentRef, appCode string, updatedAt time.Time) error {
	updated, err := r.client.EnvironmentWebAppSetting.Update().
		Where(
			entenvironmentwebappsetting.TenantID(ref.TenantID),
			entenvironmentwebappsetting.AppID(ref.AppID),
			entenvironmentwebappsetting.EnvironmentID(ref.EnvironmentID),
		).
		SetAppCode(appCode).
		SetUpdatedAt(updatedAt).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("set environment web app code: %w", err)
	}
	if updated == 0 {
		return biz.ErrEnvironmentWebAppSettingNotFound
	}
	return nil
}

func toEnvironmentWebAppSetting(row *enterprise_ent.EnvironmentWebAppSetting, subjects []*enterprise_ent.EnvironmentWebAppACL) *biz.EnvironmentWebAppSetting {
	setting := &biz.EnvironmentWebAppSetting{
		ID:            row.ID,
		TenantID:      row.TenantID,
		AppID:         row.AppID,
		EnvironmentID: row.EnvironmentID,
		AppCode:       row.AppCode,
		Enabled:       row.Enabled,
		Mode:          row.AccessMode,
		Subjects:      make([]biz.EnvironmentWebAppACL, 0, len(subjects)),
		CreatedAt:     row.CreatedAt.UTC(),
		UpdatedAt:     row.UpdatedAt.UTC(),
	}
	for _, s := range subjects {
		setting.Subjects = append(setting.Subjects, biz.EnvironmentWebAppACL{
			ID:              s.ID,
			WebAppSettingID: s.WebAppSettingID,
			SubjectType:     s.SubjectType,
			SubjectID:       s.SubjectID,
			CreatedAt:       s.CreatedAt.UTC(),
		})
	}
	return setting
}
