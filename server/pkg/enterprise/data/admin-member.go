package data

import (
	"context"
	"errors"
	"fmt"
	"time"

	"log/slog"

	"entgo.io/ent/dialect/sql"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyaccount"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/humaninputcontactidentity"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenantaccountjoin"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

type adminMemberRepo struct {
	data   *Data
	logger *slog.Logger
}

func NewAdminMemberRepo(data *Data, logger *slog.Logger) biz.AdminMemberRepo {
	return &adminMemberRepo{
		data:   data,
		logger: logger,
	}
}

func (m *adminMemberRepo) convertAccountToBizAdminMember(account *dify_ent.DifyAccount) *biz.AdminMember {
	return &biz.AdminMember{
		ID:                account.ID.String(),
		Name:              account.Name,
		Email:             account.Email,
		Status:            account.Status,
		Password:          account.Password,
		PasswordSalt:      account.PasswordSalt,
		InterfaceLanguage: account.InterfaceLanguage,
		Timezone:          account.Timezone,
		LastLoginAt:       account.LastLoginAt,
		LastLoginIp:       account.LastLoginIP,
		LastActiveAt:      account.LastActiveAt,
		InitializedAt:     account.InitializedAt,
		CreatedAt:         account.CreatedAt,
		UpdatedAt:         account.UpdatedAt,
	}
}

func (m *adminMemberRepo) selectorToAccountFilter(ctx context.Context, s *biz.Selector) ([]predicate.DifyAccount, error) {
	var res []predicate.DifyAccount
	if s == nil {
		return res, nil
	}
	if s.Name != "" {
		res = append(res, difyaccount.NameContains(s.Name))
	}
	if s.Email != "" {
		res = append(res, difyaccount.Email(s.Email))
	}
	if s.Status != "" {
		res = append(res, difyaccount.Status(s.Status))
	}
	if s.WorkspaceID != "" {
		uid, err := uuid.Parse(s.WorkspaceID)
		if err != nil {
			return nil, err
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
	return res, nil
}

func (m *adminMemberRepo) FindByID(ctx context.Context, id string) (*biz.AdminMember, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}
	account, err := m.data.difyClient.DifyAccount.Query().Where(difyaccount.ID(uid)).First(ctx)
	if data.IsNotFound(err) {
		return nil, errors2.ErrorMemberNotFound
	}
	if err != nil {
		return nil, err
	}
	return m.convertAccountToBizAdminMember(account), nil
}

func (m *adminMemberRepo) ListAll(ctx context.Context, op biz.ListOption) ([]*biz.AdminMember, int32, error) {
	limit := op.ResultPerPage
	page := op.PageNumber
	offset := pagination.CalcOffset(page, limit)
	order := dify_ent.Desc(difyaccount.FieldCreatedAt)

	filters, err := m.selectorToAccountFilter(ctx, op.Selector)
	if err != nil {
		return nil, 0, err
	}
	total, err := m.data.difyClient.DifyAccount.Query().Where(filters...).Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	accounts, err := m.data.difyClient.DifyAccount.Query().
		Where(filters...).
		Order(order).
		Offset(offset).
		Limit(int(limit)).
		All(ctx)
	if err != nil {
		return nil, int32(total), err
	}
	res := make([]*biz.AdminMember, 0, len(accounts))
	for _, account := range accounts {
		res = append(res, m.convertAccountToBizAdminMember(account))
	}
	return res, int32(total), nil
}

func (m *adminMemberRepo) Update(ctx context.Context, ba *biz.AdminMember) (*biz.AdminMember, error) {
	uid, err := uuid.Parse(ba.ID)
	if err != nil {
		return nil, err
	}
	updater, err := m.data.difyClient.DifyAccount.UpdateOneID(uid).
		SetName(ba.Name).
		SetEmail(ba.Email).
		SetNormalizedEmail(account.NormalizeEmail(ba.Email)).
		SetStatus(ba.Status).
		SetPassword(ba.Password).
		SetPasswordSalt(ba.PasswordSalt).
		SetInterfaceLanguage(ba.InterfaceLanguage).
		SetTimezone(ba.Timezone).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)

	if err != nil {
		return nil, err
	}
	return m.convertAccountToBizAdminMember(updater), nil
}

func (m *adminMemberRepo) Delete(ctx context.Context, id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	return m.data.difyClient.DifyAccount.DeleteOneID(uid).Exec(ctx)
}

func (m *adminMemberRepo) IsOwnerOfAnyWorkspace(ctx context.Context, accountID string) (bool, error) {
	acc, err := uuid.Parse(accountID)
	if err != nil {
		return true, err
	}
	_, err = m.data.difyClient.TenantAccountJoin.Query().
		Where(tenantaccountjoin.AccountID(acc), tenantaccountjoin.Role(account.WorkspaceMemberRoleOwner.String())).
		First(ctx)
	if data.IsNotFound(err) {
		return false, nil
	}

	return true, err
}

func (m *adminMemberRepo) Create(ctx context.Context, ac *biz.AdminMember) (*biz.AdminMember, error) {
	tx, err := m.data.difyClient.Tx(ctx)
	if err != nil {
		return nil, err
	}

	rollback := func(tx *dify_ent.Tx, err error) error {
		if rerr := tx.Rollback(); rerr != nil {
			if errors.Is(err, errors2.ErrorMemberAlreadyExists) {
				return err
			}
			err = fmt.Errorf("%w: %w", err, rerr)
		}
		return err
	}

	exists, err := tx.DifyAccount.Query().
		Where(difyaccount.EmailEQ(ac.Email)).
		Exist(ctx)
	if err != nil {
		return nil, rollback(tx, err)
	}
	if exists {
		m.logger.Info("admin member already exists", "email", ac.Email)
		return nil, rollback(tx, errors2.ErrorMemberAlreadyExists)
	}

	now := time.Now().UTC()
	if ac.InterfaceLanguage == "" {
		ac.InterfaceLanguage = "en-US"
	}
	if ac.Timezone == "" {
		ac.Timezone = "America/New_York"
	}

	account, err := tx.DifyAccount.Create().
		SetEmail(ac.Email).
		SetNormalizedEmail(account.NormalizeEmail(ac.Email)).
		SetName(ac.Name).
		SetStatus("active").
		SetPassword(ac.Password).
		SetPasswordSalt(ac.PasswordSalt).
		SetInterfaceLanguage(ac.InterfaceLanguage).
		SetInterfaceTheme("light").
		SetTimezone(ac.Timezone).
		SetCreatedAt(now).
		SetLastActiveAt(now).
		SetUpdatedAt(now).
		SetLastLoginAt(now).
		SetInitializedAt(now).
		SetNillableAvatar(nil).
		Save(ctx)
	if err != nil {
		return nil, rollback(tx, err)
	}
	contactID, err := uuid.NewV7()
	if err != nil {
		return nil, rollback(tx, fmt.Errorf("generate account contact ID: %w", err))
	}
	if err := tx.HumanInputContactIdentity.Create().
		SetID(contactID).
		SetSubjectType(humaninputcontactidentity.SubjectTypeAccount).
		SetAccountID(account.ID).
		SetCreatedAt(account.CreatedAt).
		SetUpdatedAt(account.CreatedAt).
		Exec(ctx); err != nil {
		return nil, rollback(tx, fmt.Errorf("create account contact: %w", err))
	}

	if err := tx.Commit(); err != nil {
		m.logger.Error("failed to commit transaction", "error", err)
		return nil, fmt.Errorf("failed to commit transaction: %w", err)
	}

	return m.convertAccountToBizAdminMember(account), nil
}

func (m *adminMemberRepo) EmailTakenByOther(ctx context.Context, email, exceptID string) (bool, error) {
	return account.EmailTakenByOther(ctx, m.data.difyClient, email, exceptID)
}

func (m *adminMemberRepo) FindBySameEmail(ctx context.Context, email string) (*biz.AdminMember, error) {
	member, err := account.FindAccountBySameEmail(ctx, m.data.difyClient, email)
	if err != nil {
		return nil, err
	}
	return m.convertAccountToBizAdminMember(member), nil
}

func (m *adminMemberRepo) Exist(ctx context.Context, email string) (bool, *biz.AdminMember, error) {
	member, err := m.data.difyClient.DifyAccount.Query().Where(difyaccount.Email(email)).First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return false, nil, nil
		}
		return false, nil, err
	}
	return true, m.convertAccountToBizAdminMember(member), nil
}

func (m *adminMemberRepo) CountAll(ctx context.Context) (int, error) {
	return m.data.difyClient.DifyAccount.Query().Count(ctx)
}

func (m *adminMemberRepo) ListFilter(ctx context.Context, selector []predicate.DifyAccount, startIndex, count int) ([]*biz.AdminMember, int, error) {
	limit := count
	if limit <= 0 {
		limit = 10
	}

	offset := max(startIndex-1, 0)

	order := dify_ent.Desc(difyaccount.FieldCreatedAt)

	total, err := m.data.difyClient.DifyAccount.Query().Where(selector...).Count(ctx)
	if err != nil {
		return nil, 0, err
	}

	accounts, err := m.data.difyClient.DifyAccount.Query().
		Where(selector...).
		Order(order).
		Offset(offset).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, 0, err
	}

	res := make([]*biz.AdminMember, 0, len(accounts))
	for _, account := range accounts {
		res = append(res, m.convertAccountToBizAdminMember(account))
	}

	return res, total, nil
}
