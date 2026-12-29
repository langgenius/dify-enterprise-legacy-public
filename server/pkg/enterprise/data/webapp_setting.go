package data

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/access"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/webappacl"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/webappsetting"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type webAppSettingRepo struct {
	data   *Data
	logger *slog.Logger
}

func convertWebAppSettingToBiz(webAppSetting *enterprise_ent.WebAppSetting) *biz.WebAppSetting {
	return &biz.WebAppSetting{
		ID:         webAppSetting.ID.String(),
		AppID:      webAppSetting.AppID.String(),
		AppCode:    webAppSetting.AppCode,
		AccessMode: webAppSetting.AccessMode.String(),
	}
}

func NewWebAppSettingRepo(data *Data, logger *slog.Logger) biz.WebAppSettingRepo {
	return &webAppSettingRepo{
		data:   data,
		logger: logger,
	}
}

func (w *webAppSettingRepo) buildSelector(ctx context.Context, selector *biz.WebAppSettingSelector) ([]predicate.WebAppSetting, error) {
	predicates := make([]predicate.WebAppSetting, 0, 6)
	if selector == nil {
		return predicates, nil
	}

	// ID
	if selector.ID != nil && *selector.ID != "" {
		id, err := uuid.Parse(*selector.ID)
		if err != nil {
			return nil, err
		}
		predicates = append(predicates, webappsetting.ID(id))
	}

	if selector.IDIn != nil {
		ids := make([]uuid.UUID, len(selector.IDIn))
		for i, id := range selector.IDIn {
			idUUID, err := uuid.Parse(id)
			if err != nil {
				return nil, err
			}
			ids[i] = idUUID
		}
		predicates = append(predicates, webappsetting.IDIn(ids...))
	}

	if selector.IDNotIn != nil {
		ids := make([]uuid.UUID, len(selector.IDNotIn))
		for i, id := range selector.IDNotIn {
			idUUID, err := uuid.Parse(id)
			if err != nil {
				return nil, err
			}
			ids[i] = idUUID
		}
		predicates = append(predicates, webappsetting.IDNotIn(ids...))
	}

	// AppID
	if selector.AppID != nil && *selector.AppID != "" {
		appID, err := uuid.Parse(*selector.AppID)
		if err != nil {
			return nil, err
		}
		predicates = append(predicates, webappsetting.AppID(appID))
	}
	if selector.AppIDIn != nil {
		appIDs := make([]uuid.UUID, len(selector.AppIDIn))
		for i, appID := range selector.AppIDIn {
			appIDUUID, err := uuid.Parse(appID)
			if err != nil {
				return nil, err
			}
			appIDs[i] = appIDUUID
		}
		predicates = append(predicates, webappsetting.AppIDIn(appIDs...))
	}
	if selector.AppIDNotIn != nil {
		appIDs := make([]uuid.UUID, len(selector.AppIDNotIn))
		for i, appID := range selector.AppIDNotIn {
			appIDUUID, err := uuid.Parse(appID)
			if err != nil {
				return nil, err
			}
			appIDs[i] = appIDUUID
		}
		predicates = append(predicates, webappsetting.AppIDNotIn(appIDs...))
	}

	// AppCode
	if selector.AppCode != nil && *selector.AppCode != "" {
		predicates = append(predicates, webappsetting.AppCode(*selector.AppCode))
	}
	if selector.AppCodeIn != nil {
		predicates = append(predicates, webappsetting.AppCodeIn(selector.AppCodeIn...))
	}
	if selector.AppCodeNotIn != nil {
		predicates = append(predicates, webappsetting.AppCodeNotIn(selector.AppCodeNotIn...))
	}

	// AccessMode
	if selector.AccessMode != nil && *selector.AccessMode != "" {
		accessMode := w.StringToAccessMode(*selector.AccessMode)
		predicates = append(predicates, webappsetting.AccessModeEQ(accessMode))
	}

	return predicates, nil
}

func (w *webAppSettingRepo) Get(ctx context.Context, selector *biz.WebAppSettingSelector) (*biz.WebAppSetting, error) {
	predicates, err := w.buildSelector(ctx, selector)
	if err != nil {
		return nil, err
	}

	webAppSettings, err := w.data.enterpriseClient.WebAppSetting.Query().Where(predicates...).First(ctx)
	if err != nil {
		return nil, err
	}

	return convertWebAppSettingToBiz(webAppSettings), nil
}

func (w *webAppSettingRepo) List(ctx context.Context, selector *biz.WebAppSettingSelector, offset int, limit int) ([]*biz.WebAppSetting, error) {
	predicates, err := w.buildSelector(ctx, selector)
	if err != nil {
		return nil, err
	}
	query := w.data.enterpriseClient.WebAppSetting.Query().
		Where(predicates...).
		Order(enterprise_ent.Desc(webappsetting.FieldCreatedAt), enterprise_ent.Asc(webappsetting.FieldID)).
		Offset(offset)
	if limit > 0 {
		query = query.Limit(limit)
	}

	webAppSettings, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	webAppSettingList := make([]*biz.WebAppSetting, len(webAppSettings))
	for i, webAppSetting := range webAppSettings {
		webAppSettingList[i] = convertWebAppSettingToBiz(webAppSetting)
	}
	return webAppSettingList, nil
}

func (w *webAppSettingRepo) Count(ctx context.Context, selector *biz.WebAppSettingSelector) (int, error) {
	predicates, err := w.buildSelector(ctx, selector)
	if err != nil {
		return 0, err
	}
	count, err := w.data.enterpriseClient.WebAppSetting.Query().Where(predicates...).Count(ctx)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (w *webAppSettingRepo) Exist(ctx context.Context, selector *biz.WebAppSettingSelector) (bool, error) {
	predicates, err := w.buildSelector(ctx, selector)
	if err != nil {
		return false, err
	}
	exist, err := w.data.enterpriseClient.WebAppSetting.Query().Where(predicates...).Exist(ctx)
	if err != nil {
		return false, err
	}
	return exist, nil
}

func (w *webAppSettingRepo) Delete(ctx context.Context, selector *biz.WebAppSettingSelector) error {
	predicates, err := w.buildSelector(ctx, selector)
	if err != nil {
		return err
	}
	_, err = w.data.enterpriseClient.WebAppSetting.Delete().Where(predicates...).Exec(ctx)
	if err != nil {
		return err
	}
	return nil
}

func (w *webAppSettingRepo) SaveAccess(ctx context.Context, change *biz.WebAppAccess) (err error) {
	appID, err := uuid.Parse(change.AppID)
	if err != nil {
		return err
	}
	subjectIDs := make([]uuid.UUID, len(change.Subjects))
	for i, subject := range change.Subjects {
		if subjectIDs[i], err = uuid.Parse(subject.SubjectID); err != nil {
			return err
		}
	}

	tx, err := w.data.enterpriseClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()

	// Writing the setting first locks its row, so two saves of one app run one after the other.
	if err = tx.WebAppSetting.Create().
		SetAppID(appID).
		SetAppCode(change.AppCode).
		SetAccessMode(change.Mode).
		OnConflictColumns(webappsetting.FieldAppID).
		Update(func(u *enterprise_ent.WebAppSettingUpsert) {
			u.UpdateAppCode()
			u.UpdateAccessMode()
			u.UpdateUpdatedAt()
		}).
		Exec(ctx); err != nil {
		return err
	}

	if change.Mode == access.ModePrivate {
		if _, err = tx.WebAppACL.Delete().Where(webappacl.AppID(appID)).Exec(ctx); err != nil {
			return err
		}
		allowed := make([]*enterprise_ent.WebAppACLCreate, len(change.Subjects))
		for i, subject := range change.Subjects {
			allowed[i] = tx.WebAppACL.Create().
				SetAppID(appID).
				SetAppCode(change.AppCode).
				SetSubjectID(subjectIDs[i]).
				SetSubjectType(access.SubjectType(subject.SubjectType))
		}
		if err = tx.WebAppACL.CreateBulk(allowed...).Exec(ctx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (w *webAppSettingRepo) ListAppIDsByAccessModes(
	ctx context.Context,
	modes []access.Mode,
) ([]string, error) {
	if len(modes) == 0 {
		return nil, nil
	}
	var rows []struct {
		AppID uuid.UUID `json:"app_id,omitempty"`
	}
	if err := w.data.enterpriseClient.WebAppSetting.Query().
		Where(webappsetting.AccessModeIn(modes...)).
		Select(webappsetting.FieldAppID).
		Scan(ctx, &rows); err != nil {
		return nil, fmt.Errorf("list app ids by access modes: %w", err)
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.AppID.String())
	}
	return out, nil
}

func (w *webAppSettingRepo) AccessModeToString(accessMode access.Mode) string {
	return accessMode.String()
}

func (w *webAppSettingRepo) StringToAccessMode(accessMode string) access.Mode {
	switch accessMode {
	case "private_all":
		return access.ModePrivateAll
	case "public":
		return access.ModePublic
	case "private":
		return access.ModePrivate
	case "sso_verified":
		return access.ModeSSOVerified
	default:
		w.logger.Warn("unknown access mode, defaulting to private", "access_mode", accessMode)
		return access.ModePrivate
	}

}
