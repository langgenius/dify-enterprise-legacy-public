package biz

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/data"
)

var ErrEnvironmentWebAppSettingAlreadyExists = errors.New("environment web app setting already exists")

type EnvironmentWebAppSetting struct {
	ID            uuid.UUID
	TenantID      uuid.UUID
	AppID         uuid.UUID
	EnvironmentID uuid.UUID
	AppCode       string
	Enabled       bool
	Mode          access.Mode
	Subjects      []EnvironmentWebAppACL
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (s *EnvironmentWebAppSetting) DeploymentRef() DeploymentRef {
	return DeploymentRef{
		TenantID:      s.TenantID,
		AppID:         s.AppID,
		EnvironmentID: s.EnvironmentID,
	}
}

func (s *EnvironmentWebAppSetting) RequiresDifyLogin() bool {
	return s.Mode != access.ModePublic
}

type EnvironmentWebAppACL struct {
	ID              uuid.UUID
	WebAppSettingID uuid.UUID
	SubjectType     access.SubjectType
	SubjectID       uuid.UUID
	CreatedAt       time.Time
}

type EnvironmentWebAppSettingRepo interface {
	data.AttachableTransactionalRepository[EnvironmentWebAppSettingTxRepo]
	Get(ctx context.Context, ref DeploymentRef) (*EnvironmentWebAppSetting, error)
	GetByAppCode(ctx context.Context, appCode string) (*EnvironmentWebAppSetting, error)
	ListByApp(ctx context.Context, tenantID, appID uuid.UUID) ([]*EnvironmentWebAppSetting, error)
}

type EnvironmentWebAppSettingTxRepo interface {
	CreateDefault(ctx context.Context, p *EnvironmentWebAppSetting) error
	Get(ctx context.Context, ref DeploymentRef) (*EnvironmentWebAppSetting, error)
	Update(ctx context.Context, p *EnvironmentWebAppSetting) error
	SetEnabled(ctx context.Context, ref DeploymentRef, enabled bool) error
	SetAppCode(ctx context.Context, ref DeploymentRef, appCode string, updatedAt time.Time) error
}

type ResolvedSubject struct {
	SubjectType access.SubjectType
	SubjectID   uuid.UUID
	Account     *SubjectAccount
	Group       *SubjectGroup
	Missing     bool
}

type SubjectAccount struct {
	ID     uuid.UUID
	Name   string
	Email  string
	Avatar string
}

type SubjectGroup struct {
	ID        uuid.UUID
	Name      string
	GroupSize int
}

type PutEnvironmentWebAppSettingCmd struct {
	Ref      DeploymentRef
	Mode     access.Mode
	Subjects []EnvironmentWebAppACLRef
}

type EnvironmentWebAppACLRef struct {
	SubjectType access.SubjectType
	SubjectID   uuid.UUID
}

type SubjectRepo interface {
	Lookup(ctx context.Context, refs []EnvironmentWebAppACLRef) ([]ResolvedSubject, error)
}

type EnvironmentWebAppSettingUsecase struct {
	repo         EnvironmentWebAppSettingRepo
	environments EnvironmentRepo
	subjects     SubjectRepo
}

func NewEnvironmentWebAppSettingUsecase(
	repo EnvironmentWebAppSettingRepo,
	environments EnvironmentRepo,
	subjects SubjectRepo,
) *EnvironmentWebAppSettingUsecase {
	return &EnvironmentWebAppSettingUsecase{repo: repo, environments: environments, subjects: subjects}
}

func (uc *EnvironmentWebAppSettingUsecase) Put(ctx context.Context, cmd PutEnvironmentWebAppSettingCmd) (*EnvironmentWebAppSetting, error) {
	if !slices.Contains(servedAccessModes, cmd.Mode) {
		return nil, ErrInvalidArgument
	}
	if err := uc.validateSubjects(ctx, cmd); err != nil {
		return nil, err
	}
	now := timeNow()
	return uc.mutate(ctx, cmd.Ref, func(ctx context.Context, settings EnvironmentWebAppSettingTxRepo, existing *EnvironmentWebAppSetting) error {
		subjects := make([]EnvironmentWebAppACL, 0, len(cmd.Subjects))
		for _, ref := range cmd.Subjects {
			subjects = append(subjects, EnvironmentWebAppACL{
				ID:              uuid.New(),
				WebAppSettingID: existing.ID,
				SubjectType:     ref.SubjectType,
				SubjectID:       ref.SubjectID,
				CreatedAt:       now,
			})
		}
		setting := &EnvironmentWebAppSetting{
			ID:            existing.ID,
			TenantID:      cmd.Ref.TenantID,
			AppID:         cmd.Ref.AppID,
			EnvironmentID: cmd.Ref.EnvironmentID,
			AppCode:       existing.AppCode,
			Enabled:       existing.Enabled,
			Mode:          cmd.Mode,
			Subjects:      subjects,
			CreatedAt:     existing.CreatedAt,
			UpdatedAt:     now,
		}
		return settings.Update(ctx, setting)
	})
}

func (uc *EnvironmentWebAppSettingUsecase) SetEnabled(ctx context.Context, ref DeploymentRef, enabled bool) (*EnvironmentWebAppSetting, error) {
	return uc.mutate(ctx, ref, func(ctx context.Context, settings EnvironmentWebAppSettingTxRepo, setting *EnvironmentWebAppSetting) error {
		if setting.Enabled == enabled {
			return nil
		}
		return settings.SetEnabled(ctx, ref, enabled)
	})
}

func (uc *EnvironmentWebAppSettingUsecase) ResetAppCode(ctx context.Context, ref DeploymentRef) (*EnvironmentWebAppSetting, error) {
	code, err := newEnvironmentAppCode()
	if err != nil {
		return nil, err
	}
	return uc.mutate(ctx, ref, func(ctx context.Context, settings EnvironmentWebAppSettingTxRepo, _ *EnvironmentWebAppSetting) error {
		return settings.SetAppCode(ctx, ref, code, timeNow())
	})
}

func (uc *EnvironmentWebAppSettingUsecase) GetByAppCode(ctx context.Context, code string) (*EnvironmentWebAppSetting, error) {
	return uc.repo.GetByAppCode(ctx, code)
}

func (uc *EnvironmentWebAppSettingUsecase) ListByApp(ctx context.Context, tenantID, appID uuid.UUID) ([]*EnvironmentWebAppSetting, error) {
	return uc.repo.ListByApp(ctx, tenantID, appID)
}

func (uc *EnvironmentWebAppSettingUsecase) mutate(
	ctx context.Context,
	ref DeploymentRef,
	apply func(context.Context, EnvironmentWebAppSettingTxRepo, *EnvironmentWebAppSetting) error,
) (*EnvironmentWebAppSetting, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	var setting *EnvironmentWebAppSetting
	if err := data.WithTx2(ctx, uc.environments, uc.repo, func(
		ctx context.Context,
		environments EnvironmentTxRepo,
		settings EnvironmentWebAppSettingTxRepo,
	) error {
		environment, err := environments.GetForUpdate(ctx, ref.EnvironmentID)
		if err != nil {
			return err
		}
		if environment.Status == appdeploy.EnvironmentStatusDeleting {
			return ErrEnvironmentNotFound
		}
		setting, err = ensureEnvironmentWebAppSetting(ctx, settings, ref)
		if err != nil || apply == nil {
			return err
		}
		if err := apply(ctx, settings, setting); err != nil {
			return err
		}
		setting, err = settings.Get(ctx, ref)
		return err
	}); err != nil {
		return nil, err
	}
	return setting, nil
}

func ensureEnvironmentWebAppSetting(
	ctx context.Context,
	settings EnvironmentWebAppSettingTxRepo,
	ref DeploymentRef,
) (*EnvironmentWebAppSetting, error) {
	setting, err := settings.Get(ctx, ref)
	if err == nil || !errors.Is(err, ErrEnvironmentWebAppSettingNotFound) {
		return setting, err
	}
	code, err := newEnvironmentAppCode()
	if err != nil {
		return nil, err
	}
	now := timeNow()
	setting = &EnvironmentWebAppSetting{
		ID:            uuid.New(),
		TenantID:      ref.TenantID,
		AppID:         ref.AppID,
		EnvironmentID: ref.EnvironmentID,
		AppCode:       code,
		Mode:          access.ModePrivateAll,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := settings.CreateDefault(ctx, setting); err != nil {
		if errors.Is(err, ErrEnvironmentWebAppSettingAlreadyExists) {
			return settings.Get(ctx, ref)
		}
		return nil, err
	}
	return settings.Get(ctx, ref)
}

const environmentAppCodeAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

const environmentAppCodeLength = 16

func newEnvironmentAppCode() (string, error) {
	code := make([]byte, environmentAppCodeLength)
	for i := range code {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(environmentAppCodeAlphabet))))
		if err != nil {
			return "", err
		}
		code[i] = environmentAppCodeAlphabet[n.Int64()]
	}
	return string(code), nil
}

func (uc *EnvironmentWebAppSettingUsecase) validateSubjects(ctx context.Context, cmd PutEnvironmentWebAppSettingCmd) error {
	if cmd.Mode != access.ModePrivate {
		if len(cmd.Subjects) != 0 {
			return ErrInvalidArgument
		}
		return nil
	}
	seen := make(map[EnvironmentWebAppACLRef]struct{}, len(cmd.Subjects))
	for _, ref := range cmd.Subjects {
		if !ref.SubjectType.Valid() || ref.SubjectID == uuid.Nil {
			return ErrInvalidArgument
		}
		if _, exists := seen[ref]; exists {
			return ErrInvalidArgument
		}
		seen[ref] = struct{}{}
	}
	subjects, err := uc.subjects.Lookup(ctx, cmd.Subjects)
	if err != nil {
		return err
	}
	for _, subject := range subjects {
		if subject.Missing {
			return ErrSubjectNotFound
		}
	}
	return nil
}

func (uc *EnvironmentWebAppSettingUsecase) GetOrDefault(ctx context.Context, ref DeploymentRef) (*EnvironmentWebAppSetting, error) {
	setting, err := uc.repo.Get(ctx, ref)
	if err == nil {
		return setting, nil
	}
	if !errors.Is(err, ErrEnvironmentWebAppSettingNotFound) {
		return nil, err
	}
	return &EnvironmentWebAppSetting{
		TenantID:      ref.TenantID,
		AppID:         ref.AppID,
		EnvironmentID: ref.EnvironmentID,
		Mode:          access.ModePrivateAll,
	}, nil
}
