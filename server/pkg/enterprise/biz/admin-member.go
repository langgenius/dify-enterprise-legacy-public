package biz

import (
	"log/slog"

	"context"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/membersync"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/util/password"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

type AdminMemberRepo interface {
	FindByID(ctx context.Context, id string) (*AdminMember, error)
	ListAll(ctx context.Context, op ListOption) (items []*AdminMember, total int32, err error)
	ListFilter(ctx context.Context, selector []predicate.DifyAccount, startIndex, count int) ([]*AdminMember, int, error)
	Update(ctx context.Context, a *AdminMember) (*AdminMember, error)
	Delete(ctx context.Context, id string) error
	Create(ctx context.Context, ac *AdminMember) (*AdminMember, error)
	Exist(ctx context.Context, email string) (bool, *AdminMember, error)
	EmailTakenByOther(ctx context.Context, email, exceptID string) (bool, error)
	FindBySameEmail(ctx context.Context, email string) (*AdminMember, error)
	CountAll(ctx context.Context) (int, error)
	IsOwnerOfAnyWorkspace(ctx context.Context, accountID string) (bool, error)
}

type AdminMember struct {
	ID                string
	Name              string
	Email             string
	Status            string
	Password          string
	PasswordSalt      string
	InterfaceLanguage string
	Timezone          string
	LastLoginAt       time.Time
	LastLoginIp       string
	LastActiveAt      time.Time
	InitializedAt     time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

type AdminMemberList struct {
	Items []*AdminMember
}

type AdminMemberUsecase struct {
	memberRepo          AdminMemberRepo
	workspaceMemberRepo AdminWorkspaceMemberRepo
	groupMemberRepo     AdminGroupMemberRepo
	logger              *slog.Logger
	difyClient          difyclient.DifyInterface
	rbacMemberRole      rbacclient.MemberRoleClient
	difyRedis           *redisutil.DifyRedis
	licenseUc           *LicenseUsecase
}

func NewAdminMemberUsecase(
	repo AdminMemberRepo,
	workspaceMemberRepo AdminWorkspaceMemberRepo,
	groupMemberRepo AdminGroupMemberRepo,
	rbacMemberRole rbacclient.MemberRoleClient,
	logger *slog.Logger,
	c *conf.Server,
	difyRedis *redisutil.DifyRedis,
	licenseUc *LicenseUsecase,
) *AdminMemberUsecase {
	timeout := difyclient.DefaultTimeout
	if c.Dify.GetTimeout() != nil {
		timeout = c.Dify.GetTimeout().AsDuration()
	}
	clientset, err := difyclient.NewForConfig(&difyclient.DifyConfig{
		Endpoint: c.Dify.Endpoint,
		ApiKey:   c.Dify.ApiKey,
		Timeout:  timeout,
	})
	if err != nil {
		panic(err)
	}
	return &AdminMemberUsecase{
		memberRepo:          repo,
		workspaceMemberRepo: workspaceMemberRepo,
		groupMemberRepo:     groupMemberRepo,
		logger:              logger,
		difyClient:          clientset,
		rbacMemberRole:      rbacMemberRole,
		difyRedis:           difyRedis,
		licenseUc:           licenseUc,
	}
}

func (uc *AdminMemberUsecase) Create(ctx context.Context, a *AdminMember) (*AdminMember, error) {
	seatQuota, err := uc.licenseUc.GetLicensedSeatQuota(ctx)
	if err != nil {
		return nil, err
	}
	if !seatQuota.IsAllowed() {
		return nil, errors.ErrorLicensedSeatLimitExceeded
	}
	if !IsValidLanguage(a.InterfaceLanguage) {
		return nil, errors.ErrorInvalidInterfaceLanguage
	}
	if !IsValidTimezone(a.Timezone) {
		return nil, errors.ErrorInvalidTimezone
	}
	if err := password.ValidatePassword(a.Password); err != nil {
		return nil, errors.ErrorInvalidPassword
	}
	_, hashed, salt, err := password.InitPassword(a.Password)
	if err != nil {
		return nil, err
	}

	taken, err := uc.memberRepo.EmailTakenByOther(ctx, a.Email, "")
	if err != nil {
		return nil, errors.NewInternalError("failed to check email existence: %v", err)
	}
	if taken {
		return nil, errors.ErrorEmailAlreadyExists
	}

	newAccount, err := uc.memberRepo.Create(ctx, &AdminMember{
		Name:              a.Name,
		Email:             a.Email,
		Password:          hashed,
		PasswordSalt:      salt,
		Status:            "active",
		InterfaceLanguage: a.InterfaceLanguage,
		Timezone:          a.Timezone,
	})
	if err == nil {
		return newAccount, nil
	}

	// Handle race condition: check if creation failed due to duplicate email
	exist, _, checkErr := uc.memberRepo.Exist(ctx, a.Email)
	if checkErr != nil {
		uc.logger.Error("failed to check if member exists after create failure", "error", checkErr.Error())
		return nil, err
	}

	if exist {
		return nil, errors.ErrorEmailAlreadyExists
	}

	return nil, err
}

func (uc *AdminMemberUsecase) Update(ctx context.Context, a *AdminMember) (*AdminMember, error) {
	account, err := uc.memberRepo.FindByID(ctx, a.ID)
	if err != nil {
		return nil, errors.ErrorMemberNotFound
	}
	if a.Name != "" {
		account.Name = a.Name
	}
	if a.Email != "" {
		if account.Email != a.Email {
			taken, err := uc.memberRepo.EmailTakenByOther(ctx, a.Email, account.ID)
			if err != nil {
				return nil, errors.NewInternalError("failed to check email existence: %v", err)
			}
			if taken {
				return nil, errors.ErrorEmailAlreadyExists
			}
		}
		account.Email = a.Email
	}
	if a.Status != "" {
		if !IsValidMemberStatus(a.Status) {
			return nil, errors.ErrorInvalidMemberStatus
		}
		account.Status = a.Status
	}
	if a.InterfaceLanguage != "" {
		if !IsValidLanguage(a.InterfaceLanguage) {
			return nil, errors.ErrorInvalidInterfaceLanguage
		}
		account.InterfaceLanguage = a.InterfaceLanguage
	}
	if a.Timezone != "" {
		if !IsValidTimezone(a.Timezone) {
			return nil, errors.ErrorInvalidTimezone
		}
		account.Timezone = a.Timezone
	}
	if a.Password != "" {
		if err = password.ValidatePassword(a.Password); err != nil {
			return nil, errors.ErrorInvalidPassword
		}
		_, hashed, salt, err := password.InitPassword(a.Password)
		if err != nil {
			return nil, err
		}
		account.Password = hashed
		account.PasswordSalt = salt
	}
	updated, err := uc.memberRepo.Update(ctx, account)
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (uc *AdminMemberUsecase) Delete(ctx context.Context, id string) error {
	_, err := uc.memberRepo.FindByID(ctx, id)
	if err != nil {
		return errors.ErrorMemberNotFound
	}

	if !uc.IsMemberDeletable(ctx, id) {
		return errors.ErrorMemberIsOwner
	}

	workspaces, err := uc.workspaceMemberRepo.ListByMemberID(ctx, id)
	if err != nil {
		uc.logger.Warn("Failed to get workspaces for member sync", "member_id", id, "error", err)
		workspaces = []*AdminWorkspaceMember{}
	}

	for _, ws := range workspaces {
		if err := uc.deleteMemberRBACBindings(ctx, ws.WorkspaceID, id); err != nil {
			return err
		}
	}

	err = uc.workspaceMemberRepo.DeleteByMemberID(ctx, id)
	if err != nil {
		uc.logger.Error("failed to delete workspace member", "error", err)
		return err
	}
	err = uc.groupMemberRepo.DeleteByMemberID(ctx, id)
	if err != nil {
		uc.logger.Error("failed to delete group member", "error", err)
		return err
	}
	if err := uc.memberRepo.Delete(ctx, id); err != nil {
		uc.logger.Error("failed to delete member", "error", err)
		return err
	}

	for _, ws := range workspaces {
		if err := membersync.QueueMemberSyncTask(ctx, uc.difyRedis, ws.WorkspaceID, id, "admin_api_member_delete", uc.logger); err != nil {
			uc.logger.Warn("Failed to queue member sync task", "workspace_id", ws.WorkspaceID, "member_id", id, "error", err)
		}
	}

	return nil
}

func (uc *AdminMemberUsecase) deleteMemberRBACBindings(ctx context.Context, workspaceID, accountID string) error {
	if !IsRBACEnabled() || uc.rbacMemberRole == nil {
		return nil
	}
	return uc.rbacMemberRole.DeleteMemberBindings(ctx, workspaceID, accountID, accountID)
}

func (m *AdminMemberUsecase) IsMemberDeletable(ctx context.Context, id string) bool {
	isOwner, err := m.memberRepo.IsOwnerOfAnyWorkspace(ctx, id)
	if err != nil {
		m.logger.Info("IsMemberDeletable check failed", "member_id", id, "error", err)
		return false
	}
	return !isOwner
}

func (uc *AdminMemberUsecase) FindByID(ctx context.Context, id string) (*AdminMember, error) {
	member, err := uc.memberRepo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.ErrorMemberNotFound
	}
	return member, nil
}

func (uc *AdminMemberUsecase) ListAll(ctx context.Context, op ListOption) ([]*AdminMember, int32, error) {
	members, total, err := uc.memberRepo.ListAll(ctx, op)
	if err != nil {
		return nil, 0, err
	}
	return members, total, nil
}
