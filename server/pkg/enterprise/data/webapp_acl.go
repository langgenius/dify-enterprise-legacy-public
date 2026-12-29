package data

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyaccount"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroup"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/webappacl"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type webAppACLRepo struct {
	data   *Data
	logger *slog.Logger
}

func convertWebAppACLToBiz(acl *enterprise_ent.WebAppACL) *biz.WebAppACL {
	return &biz.WebAppACL{
		ID:          acl.ID.String(),
		AppID:       acl.AppID.String(),
		AppCode:     acl.AppCode,
		SubjectID:   acl.SubjectID.String(),
		SubjectType: acl.SubjectType.String(),
	}
}

func NewWebAppACLRepo(data *Data, logger *slog.Logger) biz.WebAppACLRepo {
	return &webAppACLRepo{
		data:   data,
		logger: logger,
	}
}

func (w *webAppACLRepo) buildSelector(ctx context.Context, selector *biz.WebAppACLSelector) ([]predicate.WebAppACL, error) {
	predicates := make([]predicate.WebAppACL, 0, 12)
	if selector == nil {
		return predicates, nil
	}

	// ID
	if selector.ID != nil && *selector.ID != "" {
		id, err := uuid.Parse(*selector.ID)
		if err != nil {
			return nil, err
		}
		predicates = append(predicates, webappacl.ID(id))
	}

	if selector.IDIn != nil {
		ids := make([]uuid.UUID, 0, len(selector.IDIn))
		for _, id := range selector.IDIn {
			uuidID, err := uuid.Parse(id)
			if err != nil {
				return nil, err
			}
			ids = append(ids, uuidID)
		}
		predicates = append(predicates, webappacl.IDIn(ids...))
	}

	if selector.IDNotIn != nil {
		ids := make([]uuid.UUID, 0, len(selector.IDNotIn))
		for _, id := range selector.IDNotIn {
			uuidID, err := uuid.Parse(id)
			if err != nil {
				return nil, err
			}
			ids = append(ids, uuidID)
		}
		predicates = append(predicates, webappacl.IDNotIn(ids...))
	}

	// AppID
	if selector.AppID != nil && *selector.AppID != "" {
		appID, err := uuid.Parse(*selector.AppID)
		if err != nil {
			return nil, err
		}
		predicates = append(predicates, webappacl.AppID(appID))
	}

	if selector.AppIDIn != nil {
		appIDs := make([]uuid.UUID, 0, len(selector.AppIDIn))
		for _, id := range selector.AppIDIn {
			uuidID, err := uuid.Parse(id)
			if err != nil {
				return nil, err
			}
			appIDs = append(appIDs, uuidID)
		}
		predicates = append(predicates, webappacl.AppIDIn(appIDs...))
	}

	if selector.AppIDNotIn != nil {
		appIDs := make([]uuid.UUID, 0, len(selector.AppIDNotIn))
		for _, id := range selector.AppIDNotIn {
			uuidID, err := uuid.Parse(id)
			if err != nil {
				return nil, err
			}
			appIDs = append(appIDs, uuidID)
		}
		predicates = append(predicates, webappacl.AppIDNotIn(appIDs...))
	}

	// AppCode
	if selector.AppCode != nil && *selector.AppCode != "" {
		predicates = append(predicates, webappacl.AppCode(*selector.AppCode))
	}
	if selector.AppCodeIn != nil {
		predicates = append(predicates, webappacl.AppCodeIn(selector.AppCodeIn...))
	}

	// SubjectID
	if selector.SubjectID != nil && *selector.SubjectID != "" {
		subjectID, err := uuid.Parse(*selector.SubjectID)
		if err != nil {
			return nil, err
		}
		predicates = append(predicates, webappacl.SubjectID(subjectID))
	}

	if selector.SubjectIDIn != nil {
		subjectIDs := make([]uuid.UUID, 0, len(selector.SubjectIDIn))
		for _, id := range selector.SubjectIDIn {
			uuidID, err := uuid.Parse(id)
			if err != nil {
				return nil, err
			}
			subjectIDs = append(subjectIDs, uuidID)
		}
		predicates = append(predicates, webappacl.SubjectIDIn(subjectIDs...))
	}

	if selector.SubjectIDNotIn != nil {
		subjectIDs := make([]uuid.UUID, 0, len(selector.SubjectIDNotIn))
		for _, id := range selector.SubjectIDNotIn {
			uuidID, err := uuid.Parse(id)
			if err != nil {
				return nil, err
			}
			subjectIDs = append(subjectIDs, uuidID)
		}
		predicates = append(predicates, webappacl.SubjectIDNotIn(subjectIDs...))
	}

	// SubjectType
	if selector.SubjectType != nil && *selector.SubjectType != "" {
		subjectType, err := w.StringToSubjectType(*selector.SubjectType)
		if err != nil {
			return nil, err
		}
		predicates = append(predicates, webappacl.SubjectTypeEQ(subjectType))
	}

	return predicates, nil
}

func (w *webAppACLRepo) Get(ctx context.Context, selector *biz.WebAppACLSelector) (*biz.WebAppACL, error) {
	predicates, err := w.buildSelector(ctx, selector)
	if err != nil {
		return nil, err
	}

	acl, err := w.data.enterpriseClient.WebAppACL.Query().
		Where(predicates...).
		First(ctx)
	if err != nil {
		return nil, err
	}
	return convertWebAppACLToBiz(acl), nil
}

func (w *webAppACLRepo) List(ctx context.Context, selector *biz.WebAppACLSelector, offset int, limit int) ([]*biz.WebAppACL, error) {
	predicates, err := w.buildSelector(ctx, selector)
	if err != nil {
		return nil, err
	}
	query := w.data.enterpriseClient.WebAppACL.Query().
		Where(predicates...).
		Order(enterprise_ent.Desc(webappacl.FieldCreatedAt), enterprise_ent.Asc(webappacl.FieldID)).
		Offset(offset)
	if limit > 0 {
		query = query.Limit(limit)
	}

	acls, err := query.All(ctx)
	if err != nil {
		return nil, err
	}

	webAppACLs := make([]*biz.WebAppACL, 0, len(acls))
	for _, acl := range acls {
		webAppACLs = append(webAppACLs, convertWebAppACLToBiz(acl))
	}

	return webAppACLs, nil
}

func (w *webAppACLRepo) Count(ctx context.Context, selector *biz.WebAppACLSelector) (int, error) {
	predicates, err := w.buildSelector(ctx, selector)
	if err != nil {
		return 0, err
	}

	count, err := w.data.enterpriseClient.WebAppACL.Query().
		Where(predicates...).
		Count(ctx)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (w *webAppACLRepo) Exist(ctx context.Context, selector *biz.WebAppACLSelector) (bool, error) {
	predicates, err := w.buildSelector(ctx, selector)
	if err != nil {
		return false, err
	}

	exist, err := w.data.enterpriseClient.WebAppACL.Query().
		Where(predicates...).
		Exist(ctx)
	if err != nil {
		return false, err
	}
	return exist, nil
}

func (w *webAppACLRepo) Delete(ctx context.Context, selector *biz.WebAppACLSelector) error {
	predicates, err := w.buildSelector(ctx, selector)
	if err != nil {
		return err
	}

	_, err = w.data.enterpriseClient.WebAppACL.Delete().
		Where(predicates...).
		Exec(ctx)
	if err != nil {
		return err
	}
	return nil
}

func (w *webAppACLRepo) FindAllGroupsByAppID(ctx context.Context, appID string) ([]*biz.MemberGroup, error) {
	appUUID, err := uuid.Parse(appID)
	if err != nil {
		return nil, err
	}
	acls, err := w.data.enterpriseClient.WebAppACL.Query().
		Where(webappacl.AppID(appUUID)).
		Where(webappacl.SubjectTypeEQ(access.SubjectTypeGroup)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	groupIDs := make([]uuid.UUID, len(acls))
	for i, acl := range acls {
		groupIDs[i] = acl.SubjectID
	}
	// A deleted group drops out here; a failed read must not look like one.
	rows, err := w.data.enterpriseClient.MemberGroup.Query().Where(membergroup.IDIn(groupIDs...)).All(ctx)
	if err != nil {
		return nil, err
	}
	groups := make([]*biz.MemberGroup, len(rows))
	for i, group := range rows {
		groups[i] = &biz.MemberGroup{
			ID:   group.ID.String(),
			Name: group.Name,
		}
	}
	return groups, nil
}

func (w *webAppACLRepo) FindAllMembersByAppIDWithCleanup(ctx context.Context, appID string) ([]*account.AccountData, error) {
	appUUID, err := uuid.Parse(appID)
	if err != nil {
		return nil, err
	}

	acls, err := w.data.enterpriseClient.WebAppACL.Query().
		Where(webappacl.AppID(appUUID)).
		Where(webappacl.SubjectTypeEQ(access.SubjectTypeAccount)).
		All(ctx)
	if err != nil {
		return nil, err
	}

	// Collect subject IDs for batch query
	subjectIDs := make([]uuid.UUID, len(acls))
	for i, acl := range acls {
		subjectIDs[i] = acl.SubjectID
	}

	// Batch fetch all accounts
	difyAccounts, err := w.data.difyClient.DifyAccount.Query().
		Where(difyaccount.IDIn(subjectIDs...)).
		All(ctx)
	if err != nil {
		return nil, err
	}

	// Track found accounts
	foundAccountIDs := make(map[uuid.UUID]struct{}, len(difyAccounts))
	for _, account := range difyAccounts {
		foundAccountIDs[account.ID] = struct{}{}
	}

	// Delete orphaned webapp_acl entries (accounts that no longer exist in dify)
	var orphanedIDs []uuid.UUID
	for _, acl := range acls {
		if _, exists := foundAccountIDs[acl.SubjectID]; !exists {
			orphanedIDs = append(orphanedIDs, acl.SubjectID)
		}
	}
	if len(orphanedIDs) > 0 {
		w.logger.Warn("found orphaned webapp_acl entries, cleaning up",
			"app_id", appID,
			"orphaned_account_ids", orphanedIDs,
		)
		_, delErr := w.data.enterpriseClient.WebAppACL.Delete().
			Where(
				webappacl.AppID(appUUID),
				webappacl.SubjectTypeEQ(access.SubjectTypeAccount),
				webappacl.SubjectIDIn(orphanedIDs...),
			).Exec(ctx)
		if delErr != nil {
			w.logger.Error("failed to delete orphaned webapp_acl entries", "error", delErr)
		}
	}

	accounts := make([]*account.AccountData, 0, len(difyAccounts))
	for _, acc := range difyAccounts {
		avatar := ""
		if acc.Avatar != nil {
			avatar = *acc.Avatar
		}
		accounts = append(accounts, &account.AccountData{
			ID:     acc.ID.String(),
			Name:   acc.Name,
			Email:  acc.Email,
			Avatar: avatar,
		})
	}
	return accounts, nil
}

func (w *webAppACLRepo) SubjectTypeToString(subjectType access.SubjectType) string {
	return subjectType.String()
}

func (w *webAppACLRepo) StringToSubjectType(subjectType string) (access.SubjectType, error) {
	switch subjectType {
	case access.SubjectTypeAccount.String():
		return access.SubjectTypeAccount, nil
	case access.SubjectTypeGroup.String():
		return access.SubjectTypeGroup, nil
	default:
		return "", fmt.Errorf("invalid webapp acl subject type: %q", subjectType)
	}
}
