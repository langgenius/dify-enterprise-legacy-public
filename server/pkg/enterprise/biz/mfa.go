package biz

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image/png"
	"log/slog"
	"strconv"
	"strings"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/data"
	totpent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/totp"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/template"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/util/mfa"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/util/secretkey"
	"github.com/redis/go-redis/v9"
)

type MFAEnrollReq struct {
	Code string
}

type MFAEnrollRes struct {
	Token string
}

type CodeType string

const (
	TOTP_CODE   CodeType = "TOTP_CODE"
	BACKUP_CODE CodeType = "BACKUP_CODE"
)

type BackupCode struct {
	Code      string
	Used      bool
	CreatedAt time.Time
	UsedAt    time.Time
}

type MFAVerifyReq struct {
	Code string
	Type CodeType
}

type MFAVerifyRes struct {
	Token string
}

type GetEnrollMFAInfoRes struct {
	QRCode string
	Secret string
}

type MFABackupCodesRes struct {
	Codes       []string
	ValidCounts int32
	CreatedAt   time.Time
}

type TOTP struct {
	Secret string
	Status string
}

type TOTPRepo interface {
	SaveTOTP(ctx context.Context, secret string, userId string, status string) error
	GetActiveTOTP(ctx context.Context, userId string) (*TOTP, error)
	GetPendingTOTP(ctx context.Context, userId string) (*TOTP, error)
	UpdatePendingTOTPStatus(ctx context.Context, userId string, status string) error
	DeleteOldTOTP(ctx context.Context, userId string) error
	DeleteAllTOTP(ctx context.Context, userId string) error
	DeleteAllTOTPByStatus(ctx context.Context, userId string, status string) error
	ListUserWithActiveTOTP(ctx context.Context) ([]*User, error)
}

type BackupCodeRepo interface {
	GetBackupCode(ctx context.Context, code string, userId string) (*BackupCode, error)
	UpdateBackupCodeUsed(ctx context.Context, code string, userId string, used bool) error
	SaveBulkBackupCodes(ctx context.Context, codes []BackupCode, userId string) error
	GetBulkBackupCodes(ctx context.Context, userId string) ([]BackupCode, error)
	DeleteAllBackupCodesByUserID(ctx context.Context, userId string) error
	DeleteBackupCodesByUsed(ctx context.Context, userId string, used bool) error
}

type MFAUsecase struct {
	logger        *slog.Logger
	jwtKey        string
	qrCodeSize    int
	enterpriseURL string

	secretKeyManager   *secretkey.SecretKeyManager
	userRepo           UserRepo
	totpRepo           TOTPRepo
	backupCodeRepo     BackupCodeRepo
	sysConfigRepo      sysconf.SysConfigRepo
	userMFASettingRepo UserMFASettingRepo

	redis *redisutil.DifyRedis

	difyClient       difyclient.DifyInterface
	sysConfigUsecase *SysConfigUsecase
}

func NewMFAUsecase(logger *slog.Logger,
	difyRedis *redisutil.DifyRedis,
	umfasr UserMFASettingRepo, ur UserRepo, totpr TOTPRepo, bkcr BackupCodeRepo, c *conf.Server, sysConfigUsecase *SysConfigUsecase, sysConfigRepo sysconf.SysConfigRepo) (*MFAUsecase, error) {
	timeout := difyclient.DefaultTimeout
	if c.Dify.GetTimeout() != nil {
		timeout = c.Dify.GetTimeout().AsDuration()
	}
	difyClient, err := difyclient.NewForConfig(&difyclient.DifyConfig{
		Endpoint: c.Dify.Endpoint,
		ApiKey:   c.Dify.ApiKey,
		Timeout:  timeout,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create dify client: %w", err)
	}
	return &MFAUsecase{
		logger:             logger,
		jwtKey:             c.Enterprise.JwtToken,
		qrCodeSize:         200,
		enterpriseURL:      c.Enterprise.EnterpriseUrl,
		secretKeyManager:   secretkey.NewSecretKeyManager(c),
		userRepo:           ur,
		totpRepo:           totpr,
		backupCodeRepo:     bkcr,
		userMFASettingRepo: umfasr,
		redis:              difyRedis,
		difyClient:         difyClient,
		sysConfigUsecase:   sysConfigUsecase,
		sysConfigRepo:      sysConfigRepo,
	}, nil
}

// #region Register&Auth
func (uc *MFAUsecase) GetEnrollMFAInfo(ctx context.Context, user *User, issuer string) (*GetEnrollMFAInfoRes, error) {
	// clear pending totp
	if err := uc.totpRepo.DeleteAllTOTPByStatus(ctx, user.ID, totpent.StatusPending.String()); err != nil {
		return nil, err
	}

	// generate totp secret for user
	secret, err := mfa.GenerateTOPTKeyForUser(user.Email, issuer)
	if err != nil {
		return nil, err
	}
	// save totp secret to db
	if err := uc.totpRepo.SaveTOTP(ctx, secret.Secret(), user.ID, totpent.StatusPending.String()); err != nil {
		return nil, err
	}
	// return qr code and secret
	qrcodeImg, err := secret.Image(uc.qrCodeSize, uc.qrCodeSize)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, qrcodeImg); err != nil {
		return nil, err
	}
	encodedStr := base64.StdEncoding.EncodeToString(buf.Bytes())
	encodedStr = "data:image/png;base64," + encodedStr

	return &GetEnrollMFAInfoRes{
		QRCode: encodedStr,
		Secret: secret.Secret(),
	}, nil
}

func (uc *MFAUsecase) UnenrollMFA(ctx context.Context, user *User, sessionID, appTitle string) (string, error) {
	if err := uc.totpRepo.DeleteAllTOTP(ctx, user.ID); err != nil {
		return "", err
	}
	if err := uc.backupCodeRepo.DeleteAllBackupCodesByUserID(ctx, user.ID); err != nil {
		return "", err
	}
	if err := uc.SetIndividualMFAStatus(ctx, user, false, appTitle); err != nil {
		return "", err
	}

	// delete redis cache
	if err := uc.redis.Client().Del(ctx, uc.getUserMFAStatusKey(user.ID)).Err(); err != nil {
		return "", err
	}

	settings, err := uc.sysConfigUsecase.GetAuthentication(ctx, false)
	if err != nil {
		return "", err
	}

	// return non mfa token
	tokenStr, err := auth.GenerateFinalToken(user.ID, sessionID, uc.jwtKey, false, settings.DashboardSettings.GetSessionTimeout())
	if err != nil {
		return "", errors.ErrorGenerateTokenFailed
	}
	return tokenStr, nil
}

func (uc *MFAUsecase) RefreshBackupCodes(ctx context.Context, user *User, appTitle string) (*MFABackupCodesRes, error) {
	// delete old backup codes
	if err := uc.backupCodeRepo.DeleteAllBackupCodesByUserID(ctx, user.ID); err != nil {
		return nil, err
	}

	// generate 10 new backup codes, each with length of 8
	currTime := time.Now()
	codes := make([]BackupCode, 10)
	for i := range codes {
		codes[i] = BackupCode{
			Code:      uc.secretKeyManager.GenerateRandomNumberString(8),
			Used:      false,
			CreatedAt: currTime,
		}
	}
	if err := uc.backupCodeRepo.SaveBulkBackupCodes(ctx, codes, user.ID); err != nil {
		return nil, err
	}

	ret, err := uc.processBackupCodeRes(codes)
	if err != nil {
		return nil, err
	}

	mail, err := template.Manager.BuildDifyMail(
		[]string{user.Email},
		user.InterfaceLanguage,
		template.GenerateBackupCodeMailTemplate,
		map[string]string{
			"SystemName": appTitle,
			"Email":      user.Email,
			"URL":        uc.getEnterpriseMFASettingsURL(),
		},
	)
	if err != nil {
		return nil, errors.ErrorTemplateNotFound
	}
	uc.difyClient.APIV1().Mail().Send(ctx, mail, uc.logger)

	return ret, nil
}

func (uc *MFAUsecase) GetBackupCodes(ctx context.Context, userId string) (*MFABackupCodesRes, error) {
	codes, err := uc.backupCodeRepo.GetBulkBackupCodes(ctx, userId)
	if err != nil {
		return nil, err
	}
	ret, err := uc.processBackupCodeRes(codes)
	if err != nil {
		return nil, err
	}
	return ret, nil
}

func (uc *MFAUsecase) DeleteBackupCodes(ctx context.Context, userId string) error {
	if err := uc.backupCodeRepo.DeleteAllBackupCodesByUserID(ctx, userId); err != nil {
		return err
	}
	return nil
}

func (uc *MFAUsecase) DeleteMFATOTP(ctx context.Context, userId string) error {
	if err := uc.totpRepo.DeleteAllTOTP(ctx, userId); err != nil {
		return err
	}
	return nil
}

func (uc *MFAUsecase) GetDownloadBackupCodesSummary(ctx context.Context, user *User) (string, error) {
	codes, err := uc.backupCodeRepo.GetBulkBackupCodes(ctx, user.ID)
	if err != nil {
		return "", err
	}

	date := codes[0].CreatedAt.Format("2006-01-02")

	headerContent := "SAVE YOUR BACKUP CODES\nKeep these backup codes somewhere safe but accessible.\n\n"
	tailContent := fmt.Sprintf("\n(%s)\n\n * You can only use each backup code once.\n * These codes are generated on: %s.", user.Email, date)

	var codeContent strings.Builder
	rows := len(codes) / 2 // assume codes are even
	for i := range rows {
		codeContent.WriteString(fmt.Sprintf("%d. %s\t%d. %s\n", i+1, codes[i].Code, i+rows+1, codes[i+rows].Code))
	}

	content := headerContent + codeContent.String() + tailContent

	// encode with base64
	contentBase64 := base64.StdEncoding.EncodeToString([]byte(content))

	return contentBase64, nil
}

func (uc *MFAUsecase) processBackupCodeRes(codes []BackupCode) (*MFABackupCodesRes, error) {
	codeStr := make([]string, len(codes))
	var validCounts int32 = 0
	for i, code := range codes {
		codeStr[i] = code.Code
		if !code.Used {
			validCounts++
		}
	}

	ret := &MFABackupCodesRes{
		Codes:       codeStr,
		ValidCounts: validCounts,
	}
	if len(codes) > 0 {
		ret.CreatedAt = codes[0].CreatedAt
	}
	return ret, nil
}

func (uc *MFAUsecase) MFAModify(ctx context.Context, req *MFAEnrollReq, user *User, sessionID, appTitle string) (string, error) {
	topt, err := uc.totpRepo.GetPendingTOTP(ctx, user.ID)
	if err != nil {
		return "", err
	}

	// validate code
	if ok := mfa.VerifyTOPTSecret(topt.Secret, req.Code); !ok {
		return "", errors.ErrorMFAInvalidCode
	}

	// update status
	if err := uc.totpRepo.UpdatePendingTOTPStatus(ctx, user.ID, totpent.StatusActive.String()); err != nil {
		return "", err
	}

	// delete old totp
	if err := uc.totpRepo.DeleteOldTOTP(ctx, user.ID); err != nil {
		return "", err
	}

	// send mail to notify user
	mail, err := template.Manager.BuildDifyMail(
		[]string{user.Email},
		user.InterfaceLanguage,
		template.ModifyUserMFAMailTemplate,
		map[string]string{
			"SystemName": appTitle,
			"Email":      user.Email,
			"URL":        uc.getEnterpriseMFASettingsURL(),
		},
	)
	if err != nil {
		return "", errors.ErrorTemplateNotFound
	}
	uc.difyClient.APIV1().Mail().Send(ctx, mail, uc.logger)

	settings, err := uc.sysConfigUsecase.GetAuthentication(ctx, false)
	if err != nil {
		return "", err
	}

	// generate final jwt token
	_, err = auth.GenerateFinalToken(user.ID, sessionID, uc.jwtKey, true, settings.DashboardSettings.GetSessionTimeout())
	if err != nil {
		return "", errors.ErrorGenerateTokenFailed
	}

	return "success", nil
}

func (uc *MFAUsecase) MFAEnroll(ctx context.Context, req *MFAEnrollReq, user *User, sessionID, appTitle string) (*MFAEnrollRes, error) {
	// reject if user already has active totp
	existingTotp, err := uc.totpRepo.GetActiveTOTP(ctx, user.ID)
	if err == nil && existingTotp.Status == totpent.StatusActive.String() {
		// clear pending totp
		if err := uc.totpRepo.DeleteAllTOTPByStatus(ctx, user.ID, totpent.StatusPending.String()); err != nil {
			return nil, err
		}
		return nil, errors.ErrorMFAAlreadySetup
	}

	topt, err := uc.totpRepo.GetPendingTOTP(ctx, user.ID)
	if err != nil {
		return nil, err
	}

	// validate code
	if ok := mfa.VerifyTOPTSecret(topt.Secret, req.Code); !ok {
		return nil, errors.ErrorMFAInvalidCode
	}

	// update status
	if err := uc.totpRepo.UpdatePendingTOTPStatus(ctx, user.ID, totpent.StatusActive.String()); err != nil {
		return nil, err
	}

	// delete old totp
	if err := uc.totpRepo.DeleteOldTOTP(ctx, user.ID); err != nil {
		return nil, err
	}

	// turn on individual mfa status
	err = uc.SetIndividualMFAStatus(ctx, user, true, appTitle)
	if err != nil {
		return nil, err
	}

	settings, err := uc.sysConfigUsecase.GetAuthentication(ctx, false)
	if err != nil {
		return nil, err
	}

	// generate final jwt token
	tokenStr, err := auth.GenerateFinalToken(user.ID, sessionID, uc.jwtKey, true, settings.DashboardSettings.GetSessionTimeout())
	if err != nil {
		return nil, errors.ErrorGenerateTokenFailed
	}

	// generate backup codes
	_, err = uc.RefreshBackupCodes(ctx, user, appTitle)
	if err != nil {
		return nil, err
	}

	return &MFAEnrollRes{
		Token: tokenStr,
	}, nil
}

func (uc *MFAUsecase) MFAVerify(ctx context.Context, req *MFAVerifyReq, userId, sessionID string) (*MFAVerifyRes, error) {
	// validate code
	switch req.Type {
	case TOTP_CODE:
		topt, err := uc.totpRepo.GetActiveTOTP(ctx, userId)
		if err != nil {
			return nil, err
		}
		if ok := mfa.VerifyTOPTSecret(topt.Secret, req.Code); !ok {
			return nil, errors.ErrorMFAInvalidCode
		}

	case BACKUP_CODE:
		code, err := uc.backupCodeRepo.GetBackupCode(ctx, req.Code, userId)
		if err != nil {
			if data.IsNotFound(err) {
				return nil, errors.ErrorMFAInvalidCode
			}
			return nil, err
		}
		if code.Used {
			return nil, errors.ErrorMFAInvalidCode
		}
		if err := uc.backupCodeRepo.UpdateBackupCodeUsed(ctx, req.Code, userId, true); err != nil {
			return nil, err
		}

	default:
		return nil, errors.ErrorMFAInvalidCodeType
	}
	settings, err := uc.sysConfigUsecase.GetAuthentication(ctx, false)
	if err != nil {
		return nil, err
	}

	tokenStr, err := auth.GenerateFinalToken(userId, sessionID, uc.jwtKey, true, settings.DashboardSettings.GetSessionTimeout())
	if err != nil {
		return nil, errors.ErrorGenerateTokenFailed
	}
	return &MFAVerifyRes{
		Token: tokenStr,
	}, nil
}

// #endregion

// #region Status Control
type UserMFASetting struct {
	Enabled bool
}

type UserMFASettingRepo interface {
	Get(ctx context.Context, userId string) (*UserMFASetting, error)
	Update(ctx context.Context, userId string, enabled bool) error
}

const (
	MFAGlobalEnabledRedisKey = "MFA_ENABLED_GLOBAL"
)

func (uc *MFAUsecase) GetLoginTokenByMFAStatus(ctx context.Context, userId, sessionID string) (string, error) {
	enabled, err := uc.IsMFAEnabled(ctx, userId)
	if err != nil {
		return "", err
	}

	settings, err := uc.sysConfigUsecase.GetAuthentication(ctx, false)
	if err != nil {
		return "", err
	}

	tokenStr := ""
	if enabled {
		tokenStr, err = auth.GenerateTempToken(userId, sessionID, uc.jwtKey)
	} else {
		tokenStr, err = auth.GenerateFinalToken(userId, sessionID, uc.jwtKey, false, settings.DashboardSettings.GetSessionTimeout())
	}
	if err != nil {
		return "", errors.ErrorGenerateTokenFailed
	}

	return tokenStr, nil
}

func (uc *MFAUsecase) IsMFAEnabled(ctx context.Context, userId string) (bool, error) {
	ok, err := uc.IsGlobalMFAEnabled(ctx)
	if err != nil {
		return false, err
	}
	if ok {
		return true, nil
	}

	ok, err = uc.IsIndividualMFAEnabled(ctx, userId)
	if err != nil {
		return false, err
	}
	return ok, nil
}

func (uc *MFAUsecase) IsIndividualMFAEnabled(ctx context.Context, userId string) (bool, error) {
	// check redis
	enabledStr, err := uc.redis.Client().Get(ctx, uc.getUserMFAStatusKey(userId)).Result()
	if err == nil {
		return enabledStr == "true", nil
	}

	setting, err := uc.userMFASettingRepo.Get(ctx, userId)
	if err != nil {
		return false, err
	}

	enabledStr = "false"
	if setting.Enabled {
		enabledStr = "true"
	}
	err = uc.redis.Client().Set(ctx, uc.getUserMFAStatusKey(userId), enabledStr, 1*time.Hour).Err()
	if err != nil {
		return false, err
	}

	return setting.Enabled, nil
}

func (uc *MFAUsecase) IsIndividualMFASetup(ctx context.Context, userId string) (bool, error) {
	activeTOTP, err := uc.totpRepo.GetActiveTOTP(ctx, userId)
	if err != nil {
		if data.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}

	return activeTOTP.Status == totpent.StatusActive.String(), nil
}

func (uc *MFAUsecase) IsGlobalMFAEnabled(ctx context.Context) (bool, error) {
	enabledStr, err := uc.redis.Client().Get(ctx, MFAGlobalEnabledRedisKey).Result()
	if err != nil {
		if err == redis.Nil {
			status, err := sysconf.Get(ctx, uc.sysConfigRepo, sysconf.MFA_ENABLED)
			if err != nil {
				if data.IsNotFound(err) {
					err = uc.redis.Client().Set(ctx, MFAGlobalEnabledRedisKey, "false", 1*time.Hour).Err()
					if err != nil {
						return false, err
					}
					return false, nil
				}
				return false, err
			}
			enabledStr = strconv.FormatBool(*status)
			err = uc.redis.Client().Set(ctx, MFAGlobalEnabledRedisKey, enabledStr, 1*time.Hour).Err()
			if err != nil {
				return false, err
			}
			return enabledStr == "true", nil
		}
		return false, err
	}

	return enabledStr == "true", nil
}

func (uc *MFAUsecase) SetGlobalMFAStatus(ctx context.Context, userId string, enabled bool, appTitle string) error {
	enabledStr := "false"
	if enabled {
		enabledStr = "true"
	}
	err := sysconf.Set(ctx, uc.sysConfigRepo, sysconf.MFA_ENABLED, &enabled)
	if err != nil {
		return err
	}

	err = uc.redis.Client().Set(ctx, MFAGlobalEnabledRedisKey, enabledStr, 1*time.Hour).Err()
	if err != nil {
		return err
	}
	return nil
}

func (uc *MFAUsecase) SetIndividualMFAStatus(ctx context.Context, user *User, enabled bool, appTitle string) error {
	err := uc.SetIndividualMFAStatusWithoutMail(ctx, user.ID, enabled)
	if err != nil {
		return err
	}
	mail_template := template.EnableUserMFAMailTemplate
	if !enabled {
		mail_template = template.DisableUserMFAMailTemplate
	}
	mail, err := template.Manager.BuildDifyMail(
		[]string{user.Email},
		user.InterfaceLanguage,
		mail_template,
		map[string]string{
			"SystemName": appTitle,
			"Email":      user.Email,
			"URL":        uc.getEnterpriseMFASettingsURL(),
		},
	)
	if err != nil {
		return errors.ErrorTemplateNotFound
	}
	uc.difyClient.APIV1().Mail().Send(ctx, mail, uc.logger)
	return nil
}

func (uc *MFAUsecase) SetIndividualMFAStatusWithoutMail(ctx context.Context, userId string, enabled bool) error {
	err := uc.userMFASettingRepo.Update(ctx, userId, enabled)
	if err != nil {
		return err
	}
	enabledStr := "false"
	if enabled {
		enabledStr = "true"
	}
	err = uc.redis.Client().Set(ctx, uc.getUserMFAStatusKey(userId), enabledStr, 1*time.Hour).Err()
	if err != nil {
		return err
	}
	return nil
}

func (uc *MFAUsecase) getUserMFAStatusKey(userId string) string {
	return fmt.Sprintf("MFA_ENABLED_USER:%s", userId)
}

// #endregion

func (uc *MFAUsecase) getEnterpriseMFASettingsURL() string {
	return fmt.Sprintf("%s/dashboard/account-security/two-step", uc.enterpriseURL)
}
