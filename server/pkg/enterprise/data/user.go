package data

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/pkg/errors"

	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/user"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

type userRepo struct {
	data   *Data
	logger *slog.Logger
}

func NewUserRepo(data *Data, logger *slog.Logger) biz.UserRepo {
	return &userRepo{
		data:   data,
		logger: logger,
	}
}

func convertEntUserToBiz(v *ent.User) *biz.User {
	return &biz.User{
		ID:                  v.ID.String(),
		Name:                v.Name,
		Email:               v.Email,
		InterfaceLanguage:   v.InterfaceLanguage,
		Timezone:            v.Timezone,
		Salt:                v.PasswordSalt,
		Password:            v.Password,
		Status:              v.Status,
		LastActiveAt:        v.LastActiveAt,
		CreatedAt:           v.CreatedAt,
		PasswordChangedAt:   v.PasswordChangedAt,
		PasswordIsTemporary: v.PasswordIsTemporary,
		PasswordStrengthCipher: func() string {
			if v.PasswordStrengthCipher == nil {
				return ""
			}
			return *v.PasswordStrengthCipher
		}(),
	}
}

func convertBizUserToEnt(v *biz.User) *ent.User {
	return &ent.User{
		ID:                  uuid.MustParse(v.ID),
		Name:                v.Name,
		Email:               v.Email,
		InterfaceLanguage:   v.InterfaceLanguage,
		Timezone:            v.Timezone,
		PasswordSalt:        v.Salt,
		Password:            v.Password,
		Status:              v.Status,
		LastActiveAt:        v.LastActiveAt,
		CreatedAt:           v.CreatedAt,
		PasswordChangedAt:   v.PasswordChangedAt,
		PasswordIsTemporary: v.PasswordIsTemporary,
		PasswordStrengthCipher: func() *string {
			if v.PasswordStrengthCipher == "" {
				return nil
			}
			s := v.PasswordStrengthCipher
			return &s
		}(),
	}
}

func (u *userRepo) FindUserByEmail(ctx context.Context, email string) (*biz.User, error) {
	us, err := u.data.enterpriseClient.User.Query().Where(user.Email(email)).Only(ctx)
	if data.IsNotFound(err) {
		return nil, errors2.ErrorUserEmailNotFound
	}
	if err != nil {
		return nil, errors.Wrap(errors2.ErrorDatabase, err.Error())
	}
	return convertEntUserToBiz(us), nil
}

func (u *userRepo) FindUserByID(ctx context.Context, id string) (*biz.User, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, errors2.ErrorInvalidID
	}
	us, err := u.data.enterpriseClient.User.Query().Where(user.ID(uid)).Only(ctx)
	if data.IsNotFound(err) {
		return nil, errors2.ErrorUserNotFound
	}
	if err != nil {
		return nil, errors.Wrap(errors2.ErrorDatabase, err.Error())
	}
	return convertEntUserToBiz(us), nil

}

func (u *userRepo) Update(ctx context.Context, user *biz.User) error {
	entUser := convertBizUserToEnt(user)
	_, err := u.data.enterpriseClient.User.UpdateOneID(entUser.ID).
		SetName(entUser.Name).
		SetEmail(entUser.Email).
		SetInterfaceLanguage(entUser.InterfaceLanguage).
		SetTimezone(entUser.Timezone).
		SetPasswordSalt(entUser.PasswordSalt).
		SetPassword(entUser.Password).
		SetStatus(entUser.Status).
		SetNillableLastActiveAt(entUser.LastActiveAt).
		SetNillablePasswordChangedAt(entUser.PasswordChangedAt).
		SetPasswordIsTemporary(entUser.PasswordIsTemporary).
		SetNillablePasswordStrengthCipher(entUser.PasswordStrengthCipher).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	if data.IsNotFound(err) {
		return errors2.ErrorUserNotFound
	}
	if err != nil {
		return errors.Wrap(err, "failed to update user")
	}
	return err
}

func (u *userRepo) ListAll(ctx context.Context, op biz.ListOption) ([]*biz.User, *biz.Pagination, error) {
	limit := op.ResultPerPage
	pn := op.PageNumber
	offset := pagination.CalcOffset(pn, limit)

	order := ent.Asc(user.FieldCreatedAt)
	if op.Reverse {
		order = ent.Desc(user.FieldCreatedAt)
	}

	filters, err := u.selectorToUserFilter(op.Selector)
	if err != nil {
		return nil, nil, errors.Wrap(err, "invalid selector")
	}

	baseQuery := u.data.enterpriseClient.User.Query().Where(filters...)
	total, err := baseQuery.Clone().Count(ctx)
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to count users")
	}
	accounts, err := baseQuery.
		Order(order).
		Limit(int(limit)).
		Offset(offset).
		All(ctx)
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to list users")
	}

	res := []*biz.User{}

	for _, v := range accounts {
		res = append(res, convertEntUserToBiz(v))
	}
	return res, &biz.Pagination{
		TotalCount:  int32(total),
		PerPage:     limit,
		CurrentPage: pn,
		TotalPages:  pagination.CalcTotalPages(int32(total), limit),
	}, nil
}

func (u *userRepo) Create(ctx context.Context, user *biz.User) (*biz.User, error) {
	now := time.Now().UTC()
	newUser, err := u.data.enterpriseClient.User.Create().
		SetName(user.Name).
		SetEmail(user.Email).
		SetInterfaceLanguage("en-US").
		SetTimezone("America/New_York").
		SetPasswordSalt(user.Salt).
		SetPassword(user.Password).
		SetStatus(user.Status).
		SetLastActiveAt(now).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		SetNillablePasswordChangedAt(user.PasswordChangedAt).
		SetPasswordIsTemporary(user.PasswordIsTemporary).
		SetNillablePasswordStrengthCipher(func() *string {
			if user.PasswordStrengthCipher == "" {
				return nil
			}
			cipher := user.PasswordStrengthCipher
			return &cipher
		}()).
		Save(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create user")
	}
	return convertEntUserToBiz(newUser), nil
}

func (u *userRepo) Delete(ctx context.Context, id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return errors2.ErrorInvalidID
	}
	err = u.data.enterpriseClient.User.DeleteOneID(uid).Exec(ctx)

	if data.IsNotFound(err) {
		return errors2.ErrorUserNotFound
	}
	if err != nil {
		return errors.Wrapf(err, "failed to delete user with ID: %s", id)
	}
	return nil
}

func (u *userRepo) Exist(ctx context.Context, email string) (bool, *biz.User, error) {

	user, err := u.data.enterpriseClient.User.Query().Where(user.Email(email)).First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return false, nil, nil
		}
		return false, nil, err
	}
	return true, convertEntUserToBiz(user), nil

}

func (u *userRepo) selectorToUserFilter(s *biz.Selector) ([]predicate.User, error) {
	res := []predicate.User{}

	if s == nil {
		return res, nil
	}

	if s.Email != "" {
		res = append(res, user.EmailContains(s.Email))
	}

	if s.Status != "" {
		res = append(res, user.Status(s.Status))
	}

	return res, nil
}
