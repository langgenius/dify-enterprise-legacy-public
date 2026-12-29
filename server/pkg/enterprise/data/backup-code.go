package data

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/backupcode"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type backupCodeRepo struct {
	data   *Data
	logger *slog.Logger
}

func NewBackupCodeRepo(data *Data, logger *slog.Logger) biz.BackupCodeRepo {
	return &backupCodeRepo{
		data:   data,
		logger: logger,
	}
}

func convertToBizBackupCodes(backupCodes []*enterprise_ent.BackupCode) []biz.BackupCode {
	var result []biz.BackupCode
	for _, backupCode := range backupCodes {
		result = append(result, biz.BackupCode{
			Code:      backupCode.Code,
			Used:      backupCode.Used,
			CreatedAt: backupCode.CreatedAt,
			UsedAt:    backupCode.UsedAt,
		})
	}
	return result
}

func (r *backupCodeRepo) retriveBackupCode(ctx context.Context, code string, userId string) (*enterprise_ent.BackupCode, error) {
	id, parseErr := uuid.Parse(userId)
	if parseErr != nil {
		return nil, parseErr
	}

	backupCode, err := r.data.enterpriseClient.BackupCode.Query().
		Where(backupcode.And(
			backupcode.UserID(id),
			backupcode.Code(code),
		)).
		Only(ctx)
	if err != nil {
		return nil, err
	}
	return backupCode, nil
}

func (r *backupCodeRepo) GetBackupCode(ctx context.Context, code string, userId string) (*biz.BackupCode, error) {
	backupCode, err := r.retriveBackupCode(ctx, code, userId)
	if err != nil {
		return nil, err
	}
	return &biz.BackupCode{
		Code:      backupCode.Code,
		Used:      backupCode.Used,
		CreatedAt: backupCode.CreatedAt,
		UsedAt:    backupCode.UsedAt,
	}, nil
}

func (r *backupCodeRepo) UpdateBackupCodeUsed(ctx context.Context, code string, userId string, used bool) error {
	codeData, err := r.retriveBackupCode(ctx, code, userId)
	if err != nil {
		return err
	}

	_, err = r.data.enterpriseClient.BackupCode.UpdateOne(codeData).
		SetUsed(used).
		SetUsedAt(time.Now()).
		Save(ctx)
	if err != nil {
		return err
	}

	return nil
}

func (r *backupCodeRepo) SaveBulkBackupCodes(ctx context.Context, codes []biz.BackupCode, userId string) error {
	var creates []*enterprise_ent.BackupCodeCreate
	id, parseErr := uuid.Parse(userId)
	if parseErr != nil {
		return parseErr
	}
	for _, code := range codes {
		creates = append(creates, r.data.enterpriseClient.BackupCode.Create().SetCode(code.Code).SetUsed(code.Used).SetUserID(id).SetCreatedAt(code.CreatedAt))
	}
	_, err := r.data.enterpriseClient.BackupCode.CreateBulk(creates...).Save(ctx)
	if err != nil {
		return err
	}

	return nil
}

func (r *backupCodeRepo) GetBulkBackupCodes(ctx context.Context, userId string) ([]biz.BackupCode, error) {
	id, parseErr := uuid.Parse(userId)
	if parseErr != nil {
		return nil, parseErr
	}

	backupCode, err := r.data.enterpriseClient.BackupCode.Query().
		Where(backupcode.UserID(id)).
		All(ctx)

	if err != nil {
		return nil, err
	}
	return convertToBizBackupCodes(backupCode), nil
}

func (r *backupCodeRepo) DeleteAllBackupCodesByUserID(ctx context.Context, userId string) error {
	id, parseErr := uuid.Parse(userId)
	if parseErr != nil {
		return parseErr
	}

	_, err := r.data.enterpriseClient.BackupCode.Delete().
		Where(backupcode.UserID(id)).
		Exec(ctx)
	if err != nil {
		return err
	}

	return nil
}

func (r *backupCodeRepo) DeleteBackupCodesByUsed(ctx context.Context, userId string, used bool) error {
	id, parseErr := uuid.Parse(userId)
	if parseErr != nil {
		return parseErr
	}

	_, err := r.data.enterpriseClient.BackupCode.Delete().
		Where(backupcode.And(
			backupcode.UserID(id),
			backupcode.Used(used),
		)).
		Exec(ctx)
	if err != nil {
		return err
	}

	return nil
}
