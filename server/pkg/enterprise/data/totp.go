package data

import (
	"context"
	"log/slog"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/totp"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/user"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type totpRepo struct {
	data   *Data
	logger *slog.Logger
}

func NewTOTPRepo(data *Data, logger *slog.Logger) biz.TOTPRepo {
	return &totpRepo{
		data:   data,
		logger: logger,
	}
}

func convertToBizTOTP(t *enterprise_ent.TOTP) *biz.TOTP {
	return &biz.TOTP{
		Secret: t.Secret,
		Status: t.Status.String(),
	}
}

func (u *totpRepo) SaveTOTP(ctx context.Context, secret string, userId string, status string) error {
	id, parseErr := uuid.Parse(userId)
	if parseErr != nil {
		return parseErr
	}
	_, err := u.data.enterpriseClient.TOTP.Create().
		SetSecret(secret).
		SetStatus(u.toStatus(status)).
		SetUserID(id).
		Save(ctx)
	if err != nil {
		return err
	}
	return nil
}

func (u *totpRepo) DeleteAllTOTP(ctx context.Context, userId string) error {
	id, parseErr := uuid.Parse(userId)
	if parseErr != nil {
		return parseErr
	}
	_, err := u.data.enterpriseClient.TOTP.Delete().
		Where(totp.UserID(id)).
		Exec(ctx)
	if err != nil {
		return err
	}
	return nil
}

func (u *totpRepo) UpdatePendingTOTPStatus(ctx context.Context, userId string, status string) error {
	totpData, err := u.getTOTPByStatus(ctx, userId, "pending")
	if err != nil {
		return err
	}

	_, err = u.data.enterpriseClient.TOTP.UpdateOne(totpData).
		SetStatus(u.toStatus(status)).
		Save(ctx)
	if err != nil {
		return err
	}
	return nil
}

func (u *totpRepo) DeleteOldTOTP(ctx context.Context, userId string) error {
	totps, err := u.retrieveWithOrderTimeDesc(ctx, userId)
	if err != nil {
		return err
	}
	if len(totps) == 0 {
		return nil
	}

	for i := 1; i < len(totps); i++ {
		err = u.data.enterpriseClient.TOTP.DeleteOne(totps[i]).Exec(ctx)
		if err != nil {
			return err
		}
	}

	return nil
}

func (u *totpRepo) DeleteAllTOTPByStatus(ctx context.Context, userId string, status string) error {
	id, err := uuid.Parse(userId)
	if err != nil {
		return err
	}

	_, err = u.data.enterpriseClient.TOTP.Delete().
		Where(totp.UserID(id)).
		Where(totp.StatusEQ(u.toStatus(status))).
		Exec(ctx)
	if err != nil {
		return err
	}

	return nil
}

func (u *totpRepo) GetActiveTOTP(ctx context.Context, userId string) (*biz.TOTP, error) {
	totpData, err := u.getTOTPByStatus(ctx, userId, "active")
	if err != nil {
		return nil, err
	}

	return convertToBizTOTP(totpData), nil
}

func (u *totpRepo) GetPendingTOTP(ctx context.Context, userId string) (*biz.TOTP, error) {
	totpData, err := u.getTOTPByStatus(ctx, userId, "pending")
	if err != nil {
		return nil, err
	}

	return convertToBizTOTP(totpData), nil
}

func (u *totpRepo) getTOTPByStatus(ctx context.Context, userId string, status string) (*enterprise_ent.TOTP, error) {
	totps, err := u.retrieveWithOrderTimeDesc(ctx, userId)
	if err != nil {
		return nil, err
	}
	if len(totps) == 0 {
		return nil, &enterprise_ent.NotFoundError{}
	}

	// find the first totp with the desired status
	i := 0
	for i = range totps {
		if totps[i].Status == u.toStatus(status) {
			break
		}
	}
	if i == len(totps) {
		return nil, &enterprise_ent.NotFoundError{}
	}

	return totps[i], nil
}

func (u *totpRepo) retrieveWithOrderTimeDesc(ctx context.Context, userId string) ([]*enterprise_ent.TOTP, error) {
	id, parseErr := uuid.Parse(userId)
	if parseErr != nil {
		return nil, parseErr
	}

	totps, err := u.data.enterpriseClient.TOTP.Query().
		Where(totp.UserID(id)).
		Order(enterprise_ent.Desc(totp.FieldCreatedAt)).
		All(ctx)

	if err != nil {
		return nil, err
	}

	return totps, nil
}

func (u *totpRepo) ListUserWithActiveTOTP(ctx context.Context) ([]*biz.User, error) {
	users, err := u.data.enterpriseClient.User.Query().
		Where(func(s *sql.Selector) {
			t := sql.Table(totp.Table).As("t")

			s.Join(t).
				On(
					s.C(user.FieldID),
					t.C(totp.FieldUserID),
				)

			s.Where(
				sql.EQ(t.C(totp.FieldStatus), totp.StatusActive),
			)
		}).Unique(true).All(ctx)

	if err != nil {
		return nil, err
	}

	var userList []*biz.User
	for _, u := range users {
		userList = append(userList, convertEntUserToBiz(u))
	}
	return userList, nil
}

func (u *totpRepo) toStatus(status string) totp.Status {
	switch status {
	case "pending":
		return totp.StatusPending
	case "active":
		return totp.StatusActive
	default:
		return totp.DefaultStatus
	}
}
