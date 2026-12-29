package biz

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data"
)

type EnvironmentDeletionRepo interface {
	data.TransactionalRepository[EnvironmentDeletionTxRepo]
}

type EnvironmentDeletionTxRepo interface {
	FenceEnvironmentDeletion(ctx context.Context, cmd FenceEnvironmentDeletionCmd) (*Environment, error)
	PurgeDeletingEnvironment(ctx context.Context, cmd PurgeDeletingEnvironmentCmd) error
}

type FenceEnvironmentDeletionCmd struct {
	EnvironmentID uuid.UUID
	FinalizedAt   time.Time
}

type PurgeDeletingEnvironmentCmd struct {
	EnvironmentID uuid.UUID
	FinalizedAt   time.Time
}

type EnvironmentDestroyer struct {
	repo         EnvironmentDeletionRepo
	apiKeys      *APIKeyUsecase
	provisioners EnvironmentProvisioners
}

func NewEnvironmentDestroyer(
	repo EnvironmentDeletionRepo,
	apiKeys *APIKeyUsecase,
	provisioners EnvironmentProvisioners,
) *EnvironmentDestroyer {
	return &EnvironmentDestroyer{
		repo:         repo,
		apiKeys:      apiKeys,
		provisioners: provisioners,
	}
}

func (uc *EnvironmentDestroyer) Destroy(ctx context.Context, environmentID uuid.UUID) error {
	if environmentID == uuid.Nil {
		return nil
	}

	var environment *Environment
	err := data.WithTx(ctx, uc.repo, func(ctx context.Context, txDeletion EnvironmentDeletionTxRepo) error {
		var err error
		environment, err = txDeletion.FenceEnvironmentDeletion(ctx, FenceEnvironmentDeletionCmd{
			EnvironmentID: environmentID,
			FinalizedAt:   timeNow(),
		})
		return err
	})
	if errors.Is(err, ErrEnvironmentNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	if err := uc.apiKeys.DeleteByEnvironment(ctx, environmentID); err != nil {
		return err
	}
	provisioner, err := provisionerForBackend(uc.provisioners, environment.Backend)
	if err != nil {
		return err
	}
	if provisioner != nil {
		if err := provisioner.TeardownEnvironment(ctx, environmentSpecFromEnvironment(environment)); err != nil {
			return err
		}
	}

	return data.WithTx(ctx, uc.repo, func(ctx context.Context, txDeletion EnvironmentDeletionTxRepo) error {
		return txDeletion.PurgeDeletingEnvironment(ctx, PurgeDeletingEnvironmentCmd{
			EnvironmentID: environmentID,
			FinalizedAt:   timeNow(),
		})
	})
}
