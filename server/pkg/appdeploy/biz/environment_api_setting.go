package biz

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/data"
)

type EnvironmentAPISetting struct {
	ID            uuid.UUID
	TenantID      uuid.UUID
	AppID         uuid.UUID
	EnvironmentID uuid.UUID
	Enabled       bool
	Generation    int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type EnvironmentAPISettingRepo interface {
	data.AttachableTransactionalRepository[EnvironmentAPISettingTxRepo]

	Get(ctx context.Context, ref DeploymentRef) (*EnvironmentAPISetting, error)
	ListByApp(ctx context.Context, tenantID, appID uuid.UUID) ([]*EnvironmentAPISetting, error)
}

type EnvironmentAPISettingTxRepo interface {
	SetEnabled(ctx context.Context, ref DeploymentRef, enabled bool) (*EnvironmentAPISetting, error)
}

type EnvironmentAPISettingUsecase struct {
	repo         EnvironmentAPISettingRepo
	environments EnvironmentRepo
	routes       *APITokenRouteUsecase
}

func NewEnvironmentAPISettingUsecase(
	repo EnvironmentAPISettingRepo,
	environments EnvironmentRepo,
	routes *APITokenRouteUsecase,
) *EnvironmentAPISettingUsecase {
	return &EnvironmentAPISettingUsecase{repo: repo, environments: environments, routes: routes}
}

func (uc *EnvironmentAPISettingUsecase) GetOrDefault(ctx context.Context, ref DeploymentRef) (*EnvironmentAPISetting, error) {
	setting, err := uc.repo.Get(ctx, ref)
	if err == nil {
		return setting, nil
	}
	if !errors.Is(err, ErrEnvironmentAPISettingNotFound) {
		return nil, err
	}
	return &EnvironmentAPISetting{
		TenantID:      ref.TenantID,
		AppID:         ref.AppID,
		EnvironmentID: ref.EnvironmentID,
	}, nil
}

func (uc *EnvironmentAPISettingUsecase) ListByApp(ctx context.Context, tenantID, appID uuid.UUID) ([]*EnvironmentAPISetting, error) {
	return uc.repo.ListByApp(ctx, tenantID, appID)
}

func (uc *EnvironmentAPISettingUsecase) SetEnabled(ctx context.Context, ref DeploymentRef, enabled bool) (*EnvironmentAPISetting, error) {
	var setting *EnvironmentAPISetting
	if err := data.WithTx2(ctx, uc.environments, uc.repo, func(
		ctx context.Context,
		environments EnvironmentTxRepo,
		settings EnvironmentAPISettingTxRepo,
	) error {
		environment, err := environments.GetForUpdate(ctx, ref.EnvironmentID)
		if err != nil {
			return err
		}
		if environment.Status == appdeploy.EnvironmentStatusDeleting {
			return ErrEnvironmentNotFound
		}
		setting, err = settings.SetEnabled(ctx, ref, enabled)
		return err
	}); err != nil {
		return nil, err
	}
	if err := uc.routes.AdvanceRouteEpoch(ctx, ref, setting.Generation); err != nil {
		return nil, fmt.Errorf("advance developer api route epoch: %w", err)
	}
	if err := uc.routes.InvalidateDeploymentStrict(ctx, ref); err != nil {
		return nil, fmt.Errorf("invalidate developer api routes: %w", err)
	}
	return setting, nil
}
