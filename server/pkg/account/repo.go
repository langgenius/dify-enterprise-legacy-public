package account

import (
	"context"
	stderrors "errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyaccount"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyaccountintegrates"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyenduser"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difysite"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/humaninputcontactidentity"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenantaccountjoin"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroup"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroupjoin"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

type MemberRepo interface {
	FindByID(ctx context.Context, id string) (*Account, error)
	FindByIDs(ctx context.Context, ids []string) ([]*Account, error)
	FindByEmail(ctx context.Context, email string) (*Account, error)
	FindByEmailIgnoreCase(ctx context.Context, email string) (*Account, error)
	ListAll(ctx context.Context, op ListOption) ([]*Account, *Pagination, error)
	Update(ctx context.Context, a *Account) error
	Delete(ctx context.Context, id string) error
	Create(ctx context.Context, ac *Account) (*Account, error)
	Exist(ctx context.Context, email string) (bool, *Account, error)
	EmailTakenByOther(ctx context.Context, email, exceptID string) (bool, error)
	EndUser(ctx context.Context, appCode string, sessionID string) (*EndUser, error)
	EndUserByApp(ctx context.Context, tenantID string, appID string, sessionID string) (*EndUser, error)

	CountMembersByKeyword(ctx context.Context, keyword string) (int, error)
	FindMembersByKeyword(ctx context.Context, keyword string, offset int, limit int) ([]*AccountData, error)
	CountMembersByKeywordAndWhitelist(ctx context.Context, keyword string, accountIDs []string) (int, error)
	FindMembersByKeywordAndWhitelist(ctx context.Context, keyword string, accountIDs []string, offset int, limit int) ([]*AccountData, error)
	FindAccountDataByIDs(ctx context.Context, ids []string) ([]*AccountData, error)
	CountMembersByGroupIDs(ctx context.Context, groupIDs []string) (map[string]int, error)

	IsOwnerOfAnyWorkspace(ctx context.Context, accountID string) (bool, error)
}

type memberRepo struct {
	difyClient       *dify_ent.Client
	enterpriseClient *enterprise_ent.Client
	driver           common.DBDriver
	stagingThreshold int
	stagingMax       int
	logger           *slog.Logger
}

func NewMemberRepo(
	difyClient data.DifyClient,
	enterpriseClient data.EnterpriseClient,
	driver common.DBDriver,
	logger *slog.Logger,
) MemberRepo {
	stagingThreshold := data.DefaultStagingThreshold
	stagingMax := data.DefaultStagingMaxCandidates
	return &memberRepo{
		difyClient:       difyClient,
		enterpriseClient: enterpriseClient,
		driver:           driver,
		stagingThreshold: stagingThreshold,
		stagingMax:       stagingMax,
		logger:           logger,
	}
}

func (m *memberRepo) logStagingFailure(ctx context.Context, err error, candidateSize int, scopeType string) {
	stagingCtx := data.ExtractAccountFilterStagingFailureContext(err, m.stagingThreshold, m.stagingMax)
	m.logger.ErrorContext(
		ctx,
		"account filter staging failed",
		"candidate_size", candidateSize,
		"threshold", stagingCtx.Threshold,
		"max_candidates", stagingCtx.MaxCandidates,
		"scope_type", scopeType,
		"request_id", stagingCtx.RequestID,
		"error", err,
	)
}

func (m *memberRepo) FindByID(ctx context.Context, id string) (*Account, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}
	member, err := m.difyClient.DifyAccount.Query().Where(difyaccount.ID(uid)).First(ctx)
	if data.IsNotFound(err) {
		return nil, errors.ErrorMemberNotFound
	}
	if err != nil {
		return nil, err
	}
	return convertAccountToBiz(member), nil
}

func (m *memberRepo) FindByIDs(ctx context.Context, ids []string) ([]*Account, error) {
	if len(ids) == 0 {
		return []*Account{}, nil
	}
	uuids := make([]uuid.UUID, 0, len(ids))
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		uid, err := uuid.Parse(strings.TrimSpace(id))
		if err != nil {
			return nil, err
		}
		if _, ok := seen[uid]; ok {
			continue
		}
		seen[uid] = struct{}{}
		uuids = append(uuids, uid)
	}
	rows, err := m.difyClient.DifyAccount.Query().
		Where(difyaccount.IDIn(uuids...)).
		All(ctx)
	if data.IsNotFound(err) {
		return []*Account{}, nil
	}
	if err != nil {
		return nil, err
	}
	accounts := make([]*Account, 0, len(rows))
	for _, row := range rows {
		accounts = append(accounts, convertAccountToBiz(row))
	}
	return accounts, nil
}

func (m *memberRepo) FindByEmail(ctx context.Context, email string) (*Account, error) {
	member, err := m.difyClient.DifyAccount.Query().Where(difyaccount.Email(email)).First(ctx)
	if data.IsNotFound(err) {
		return nil, errors.ErrorMemberNotFound
	}
	if err != nil {
		return nil, err
	}
	return convertAccountToBiz(member), nil
}

// FindByEmailIgnoreCase resolves an SSO email the way Dify core resolves accounts: the exact
// address first, then the oldest account with the same normalized email. The case-insensitive
// match last keeps rows whose normalized_email is still NULL reachable.
func (m *memberRepo) FindByEmailIgnoreCase(ctx context.Context, email string) (*Account, error) {
	member, err := FindAccountBySameEmail(ctx, m.difyClient, email)
	if err != nil {
		return nil, err
	}
	return convertAccountToBiz(member), nil
}

func (m *memberRepo) ListAll(ctx context.Context, op ListOption) ([]*Account, *Pagination, error) {
	limit := op.ResultPerPage
	pn := op.PageNumber
	offset := pagination.CalcOffset(pn, limit)

	order := dify_ent.Asc(difyaccount.FieldCreatedAt)
	if op.Reverse {
		order = dify_ent.Desc(difyaccount.FieldCreatedAt)
	}

	filters, cleanup, err := m.selectorToAccountFilter(ctx, op.Selector)
	if err != nil {
		return nil, nil, err
	}
	if cleanup != nil {
		defer cleanup()
	}

	// Reuse baseQuery for both count and data fetch
	baseQuery := m.difyClient.DifyAccount.Query().Where(filters...)
	total, err := baseQuery.Clone().Count(ctx)
	if err != nil {
		return nil, nil, err
	}

	accounts, err := baseQuery.Clone().
		Order(order, dify_ent.Asc(difyaccount.FieldID)).
		Limit(int(limit)).
		Offset(offset).
		All(ctx)
	if err != nil {
		return nil, nil, err
	}

	ac, err := m.convertAccontsDataToBiz(ctx, accounts)
	if err != nil {
		return nil, nil, err
	}
	return ac, &Pagination{
		TotalCount:  int32(total),
		PerPage:     limit,
		CurrentPage: pn,
		TotalPages:  pagination.CalcTotalPages(int32(total), limit),
	}, nil
}

func (m *memberRepo) Update(ctx context.Context, a *Account) error {
	uid, err := uuid.Parse(a.ID)
	if err != nil {
		return err
	}
	_, err = m.difyClient.DifyAccount.UpdateOneID(uid).
		SetName(a.Name).
		SetEmail(a.Email).
		SetNormalizedEmail(NormalizeEmail(a.Email)).
		SetStatus(a.Status).
		SetPassword(a.Password).
		SetPasswordSalt(a.PasswordSalt).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	return err
}

func (m *memberRepo) Delete(ctx context.Context, id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	err = m.difyClient.DifyAccount.DeleteOneID(uid).Exec(ctx)
	if err != nil {
		return err
	}

	_, err = m.difyClient.TenantAccountJoin.Delete().Where(tenantaccountjoin.AccountID(uid)).Exec(ctx)
	if err != nil {
		return err
	}

	return m.DeleteAccountIntegrate(ctx, id)
}

func (m *memberRepo) DeleteAccountIntegrate(ctx context.Context, id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	_, err = m.difyClient.DifyAccountIntegrates.Delete().Where(difyaccountintegrates.AccountID(uid)).Exec(ctx)
	return err
}

func (m *memberRepo) convertAccontsDataToBiz(ctx context.Context, accounts []*dify_ent.DifyAccount) ([]*Account, error) {
	res := []*Account{}

	for _, v := range accounts {
		res = append(res, &Account{
			ID:           v.ID.String(),
			Email:        v.Email,
			Name:         v.Name,
			Status:       v.Status,
			CreatedAt:    v.CreatedAt,
			LastActiveAt: v.LastActiveAt,
			LastLoginIp:  v.LastLoginIP,
		})
	}
	return res, nil
}

func convertAccountToBiz(a *dify_ent.DifyAccount) *Account {
	return &Account{
		ID:           a.ID.String(),
		Name:         a.Name,
		Email:        a.Email,
		Status:       a.Status,
		CreatedAt:    a.CreatedAt,
		LastActiveAt: a.LastActiveAt,
		LastLoginIp:  a.LastLoginIP,
		Password:     a.Password,
		PasswordSalt: a.PasswordSalt,
	}
}

func (m *memberRepo) selectorToAccountFilter(ctx context.Context, s *Selector) ([]predicate.DifyAccount, func(), error) {
	res := []predicate.DifyAccount{}
	var cleanupFns []func()
	composeCleanup := func() func() {
		if len(cleanupFns) == 0 {
			return nil
		}
		return func() {
			for _, fn := range cleanupFns {
				fn()
			}
		}
	}

	if s == nil {
		return res, nil, nil
	}
	if s.Email != "" {
		res = append(res, difyaccount.EmailContains(s.Email))
	}

	if s.Status != "" {
		res = append(res, difyaccount.Status(s.Status))
	}

	if s.WorkspaceID != "" {
		uid, err := uuid.Parse(s.WorkspaceID)
		if err != nil {
			return nil, nil, errors.ErrorInvalidID
		}
		// Use EXISTS subquery for better performance with large datasets
		res = append(res, func(selector *sql.Selector) {
			t := sql.Table(tenantaccountjoin.Table)
			selector.Where(
				sql.Exists(
					sql.Select().
						From(t).
						Where(sql.And(
							sql.ColumnsEQ(t.C(tenantaccountjoin.FieldAccountID), selector.C(difyaccount.FieldID)),
							sql.EQ(t.C(tenantaccountjoin.FieldTenantID), uid),
						)),
				),
			)
		})
	}

	if s.GroupName != "" {
		// join membergroup with membergroupjoin, then search by group name
		accountIDs, err := m.enterpriseClient.MemberGroupJoin.Query().
			Where(func(se *sql.Selector) {
				t := sql.Table(membergroup.Table).As("t")
				se.Join(t).On(
					t.C(membergroup.FieldID),
					se.C(membergroupjoin.FieldMemberGroupID),
				)
				se.Where(sql.Like(t.C(membergroup.FieldName), "%"+s.GroupName+"%"))
			}).
			Unique(true).
			Select(membergroupjoin.FieldAccountID).
			Strings(ctx)
		if err != nil {
			return nil, nil, err
		}

		uuids := make([]uuid.UUID, 0, len(accountIDs))
		for _, idStr := range accountIDs {
			uid, err := uuid.Parse(idStr)
			if err != nil {
				return nil, nil, err
			}
			uuids = append(uuids, uid)
		}

		if len(uuids) > 0 {
			filterPredicate, cleanup, strategyErr := data.BuildAccountFilterInPredicate(
				ctx,
				m.driver,
				m.logger,
				m.difyClient,
				difyaccount.FieldID,
				uuids,
				data.AccountFilterScopeGroupName,
				m.stagingThreshold,
				m.stagingMax,
			)
			if strategyErr != nil {
				m.logStagingFailure(ctx, strategyErr, len(uuids), data.AccountFilterScopeGroupName)
				return nil, nil, strategyErr
			}
			res = append(res, filterPredicate)
			cleanupFns = append(cleanupFns, cleanup)
		} else {
			// if no account found, no result will be returned
			return []predicate.DifyAccount{difyaccount.IDIn()}, composeCleanup(), nil
		}
	}
	return res, composeCleanup(), nil
}

func (m *memberRepo) Create(ctx context.Context, ac *Account) (*Account, error) {
	contactID, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("generate account contact ID: %w", err)
	}

	tx, err := m.difyClient.Tx(ctx)
	if err != nil {
		return nil, err
	}
	rollback := func(cause error) error {
		if err := tx.Rollback(); err != nil {
			return stderrors.Join(cause, err)
		}
		return cause
	}

	now := time.Now().UTC()
	account, err := tx.DifyAccount.Create().
		SetEmail(ac.Email).
		SetNormalizedEmail(NormalizeEmail(ac.Email)).
		SetName(ac.Name).
		SetStatus(ac.Status).
		SetPassword(ac.Password).
		SetPasswordSalt(ac.PasswordSalt).
		SetInterfaceLanguage("en-US").
		SetInterfaceTheme("light").
		SetTimezone("America/New_York").
		SetCreatedAt(now).
		SetLastActiveAt(now).
		SetUpdatedAt(now).
		SetInitializedAt(now).
		SetNillableAvatar(nil).
		Save(ctx)
	if err != nil {
		return nil, rollback(err)
	}
	if err := tx.HumanInputContactIdentity.Create().
		SetID(contactID).
		SetSubjectType(humaninputcontactidentity.SubjectTypeAccount).
		SetAccountID(account.ID).
		SetCreatedAt(account.CreatedAt).
		SetUpdatedAt(account.CreatedAt).
		Exec(ctx); err != nil {
		return nil, rollback(fmt.Errorf("create account contact: %w", err))
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return convertAccountToBiz(account), nil
}

func (m *memberRepo) Exist(ctx context.Context, email string) (bool, *Account, error) {
	member, err := m.difyClient.DifyAccount.Query().Where(difyaccount.Email(email)).First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return false, nil, nil
		}
		return false, nil, err
	}
	return true, convertAccountToBiz(member), nil
}

func (m *memberRepo) EmailTakenByOther(ctx context.Context, email, exceptID string) (bool, error) {
	return EmailTakenByOther(ctx, m.difyClient, email, exceptID)
}

func (m *memberRepo) EndUser(ctx context.Context, appCode string, sessionID string) (*EndUser, error) {
	site, err := m.difyClient.DifySite.Query().Where(difysite.Code(appCode), difysite.Status("normal")).First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, errors.ErrorAppNotFound
		}
		return nil, err
	}

	app, err := m.difyClient.DifyApp.Query().Where(difyapp.ID(site.AppID), difyapp.Status("normal"), difyapp.EnableSite(true)).First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, errors.ErrorAppNotFound
		}
		return nil, err
	}
	return m.EndUserByApp(ctx, app.TenantID.String(), app.ID.String(), sessionID)
}

func (m *memberRepo) EndUserByApp(ctx context.Context, tenantID string, appID string, sessionID string) (*EndUser, error) {
	enduser, err := m.difyClient.DifyEndUser.Query().Where(difyenduser.TenantID(tenantID), difyenduser.AppID(appID), difyenduser.IsAnonymous(false), difyenduser.Type("browser"), difyenduser.SessionID(sessionID)).First(ctx)
	if err != nil {
		if !data.IsNotFound(err) {
			return nil, err
		}
		enduser, err = m.difyClient.DifyEndUser.Create().
			SetTenantID(tenantID).
			SetName("enterpriseuser").
			SetAppID(appID).
			SetType("browser").
			SetIsAnonymous(false).
			SetExternalUserID("enterpriseuser").
			SetSessionID(sessionID).Save(ctx)
		if err != nil {
			return nil, err
		}
	}
	return convertEndUserToBiz(enduser, EndUserJwt{
		AppID:  appID,
		SiteID: appID,
	}), nil
}

func convertEndUserToBiz(row *dify_ent.DifyEndUser, jwt EndUserJwt) *EndUser {
	name := ""
	if row.Name != nil {
		name = *row.Name
	}
	return &EndUser{
		ID:             row.ID.String(),
		TenantID:       row.TenantID,
		Name:           name,
		AppID:          row.AppID,
		Type:           row.Type,
		ExternalUserID: row.ExternalUserID,
		IsAnonymous:    row.IsAnonymous,
		SessionID:      row.SessionID,
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
		EndUserJwt:     jwt,
	}
}

func (m *memberRepo) CountMembersByKeyword(ctx context.Context, keyword string) (int, error) {
	count, err := m.difyClient.DifyAccount.Query().
		Where(difyaccount.Or(
			difyaccount.NameContains(keyword),
			difyaccount.EmailContains(keyword),
		)).
		Count(ctx)

	if err != nil {
		return 0, err
	}
	return count, nil
}

func (m *memberRepo) FindMembersByKeyword(ctx context.Context, keyword string, offset int, limit int) ([]*AccountData, error) {
	accounts, err := m.difyClient.DifyAccount.Query().
		Where(difyaccount.Or(
			difyaccount.NameContains(keyword),
			difyaccount.EmailContains(keyword),
		)).
		Order(dify_ent.Desc(difyaccount.FieldCreatedAt)).
		Order(dify_ent.Asc(difyaccount.FieldID)).
		Offset(offset).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, err
	}
	accountData := make([]*AccountData, len(accounts))
	for i, account := range accounts {
		avatar := ""
		if account.Avatar != nil {
			avatar = *account.Avatar
		}
		accountData[i] = &AccountData{
			ID:     account.ID.String(),
			Name:   account.Name,
			Email:  account.Email,
			Avatar: avatar,
		}
	}
	return accountData, nil
}

func (m *memberRepo) CountMembersByKeywordAndWhitelist(ctx context.Context, keyword string, accountIDs []string) (int, error) {
	ids := make([]uuid.UUID, len(accountIDs))
	for i, idStr := range accountIDs {
		uid, err := uuid.Parse(idStr)
		if err != nil {
			return 0, err
		}
		ids[i] = uid
	}

	filterPredicate, cleanup, strategyErr := data.BuildAccountFilterInPredicate(
		ctx,
		m.driver,
		m.logger,
		m.difyClient,
		difyaccount.FieldID,
		ids,
		data.AccountFilterScopeWhitelistCount,
		m.stagingThreshold,
		m.stagingMax,
	)
	if strategyErr != nil {
		m.logStagingFailure(ctx, strategyErr, len(ids), data.AccountFilterScopeWhitelistCount)
		return 0, strategyErr
	}
	defer cleanup()

	count, err := m.difyClient.DifyAccount.Query().
		Where(difyaccount.Or(
			difyaccount.NameContains(keyword),
			difyaccount.EmailContains(keyword),
		)).
		Where(filterPredicate).
		Count(ctx)
	if err != nil {
		return 0, err
	}

	return count, nil
}

func (m *memberRepo) FindMembersByKeywordAndWhitelist(ctx context.Context, keyword string, accountIDs []string, offset int, limit int) ([]*AccountData, error) {
	ids := make([]uuid.UUID, len(accountIDs))
	for i, idStr := range accountIDs {
		uid, err := uuid.Parse(idStr)
		if err != nil {
			return nil, err
		}
		ids[i] = uid
	}
	filterPredicate, cleanup, strategyErr := data.BuildAccountFilterInPredicate(
		ctx,
		m.driver,
		m.logger,
		m.difyClient,
		difyaccount.FieldID,
		ids,
		data.AccountFilterScopeWhitelistList,
		m.stagingThreshold,
		m.stagingMax,
	)
	if strategyErr != nil {
		m.logStagingFailure(ctx, strategyErr, len(ids), data.AccountFilterScopeWhitelistList)
		return nil, strategyErr
	}
	defer cleanup()

	accounts, err := m.difyClient.DifyAccount.Query().
		Where(difyaccount.Or(
			difyaccount.NameContains(keyword),
			difyaccount.EmailContains(keyword),
		)).
		Where(filterPredicate).
		Order(dify_ent.Desc(difyaccount.FieldCreatedAt)).
		Order(dify_ent.Asc(difyaccount.FieldID)).
		Offset(offset).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, err
	}
	accountData := make([]*AccountData, len(accounts))
	for i, account := range accounts {
		avatar := ""
		if account.Avatar != nil {
			avatar = *account.Avatar
		}
		accountData[i] = &AccountData{
			ID:     account.ID.String(),
			Name:   account.Name,
			Email:  account.Email,
			Avatar: avatar,
		}
	}
	return accountData, nil
}

func (m *memberRepo) FindAccountDataByIDs(ctx context.Context, ids []string) ([]*AccountData, error) {
	if len(ids) == 0 {
		return []*AccountData{}, nil
	}
	uuids := make([]uuid.UUID, 0, len(ids))
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		uid, err := uuid.Parse(strings.TrimSpace(id))
		if err != nil {
			return nil, err
		}
		if _, ok := seen[uid]; ok {
			continue
		}
		seen[uid] = struct{}{}
		uuids = append(uuids, uid)
	}
	rows, err := m.difyClient.DifyAccount.Query().
		Where(difyaccount.IDIn(uuids...)).
		All(ctx)
	if data.IsNotFound(err) {
		return []*AccountData{}, nil
	}
	if err != nil {
		return nil, err
	}
	accountData := make([]*AccountData, 0, len(rows))
	for _, row := range rows {
		avatar := ""
		if row.Avatar != nil {
			avatar = *row.Avatar
		}
		accountData = append(accountData, &AccountData{
			ID:     row.ID.String(),
			Name:   row.Name,
			Email:  row.Email,
			Avatar: avatar,
		})
	}
	return accountData, nil
}

func (m *memberRepo) CountMembersByGroupIDs(ctx context.Context, groupIDs []string) (map[string]int, error) {
	if len(groupIDs) == 0 {
		return map[string]int{}, nil
	}
	groupUUIDs := make([]uuid.UUID, len(groupIDs))
	for i, groupID := range groupIDs {
		groupUUID, err := uuid.Parse(groupID)
		if err != nil {
			return nil, err
		}
		groupUUIDs[i] = groupUUID
	}

	var results []struct {
		GroupID uuid.UUID `json:"member_group_id"`
		Count   int       `json:"count"`
	}

	err := m.enterpriseClient.MemberGroupJoin.Query().
		Where(membergroupjoin.MemberGroupIDIn(groupUUIDs...)).
		GroupBy(membergroupjoin.FieldMemberGroupID).
		Aggregate(enterprise_ent.Count()).
		Scan(ctx, &results)
	if err != nil {
		return nil, err
	}

	counts := make(map[string]int, len(results))
	for _, res := range results {
		counts[res.GroupID.String()] = res.Count
	}
	for _, id := range groupIDs {
		if _, exists := counts[id]; !exists {
			counts[id] = 0
		}
	}
	return counts, nil
}

func (m *memberRepo) IsOwnerOfAnyWorkspace(ctx context.Context, accountID string) (bool, error) {
	account, err := uuid.Parse(accountID)
	if err != nil {
		return true, err
	}
	_, err = m.difyClient.TenantAccountJoin.Query().
		Where(tenantaccountjoin.AccountID(account), tenantaccountjoin.Role(WorkspaceMemberRoleOwner.String())).
		First(ctx)
	if data.IsNotFound(err) {
		return false, nil
	}

	return true, err
}
