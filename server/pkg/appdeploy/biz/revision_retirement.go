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

var ErrRevisionRetirementNotFound = errors.New("revision retirement not found")

type RevisionRetirement struct {
	ID                   uuid.UUID
	DeploymentID         uuid.UUID
	RevisionID           uuid.UUID
	AssignmentGeneration int64
	State                appdeploy.RevisionRetirementState
	ForcePruneAt         time.Time
	PrunedAt             *time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

type RevisionRetirementRef struct {
	TenantID             uuid.UUID
	EnvironmentID        uuid.UUID
	DeploymentID         uuid.UUID
	RevisionID           uuid.UUID
	AssignmentGeneration int64
}

func (r *RevisionRetirement) Validate() error {
	if r == nil {
		return fmt.Errorf("revision retirement is required: %w", ErrInvalidArgument)
	}
	if r.ID == uuid.Nil || r.DeploymentID == uuid.Nil || r.RevisionID == uuid.Nil {
		return fmt.Errorf("revision retirement ids are required: %w", ErrInvalidArgument)
	}
	if r.AssignmentGeneration <= 0 {
		return fmt.Errorf("revision retirement assignment generation is invalid: %w", ErrInvalidArgument)
	}
	if r.State != appdeploy.RevisionRetirementStatePending {
		return fmt.Errorf("revision retirement must start pending: %w", ErrInvalidArgument)
	}
	if r.ForcePruneAt.IsZero() || !r.ForcePruneAt.After(r.CreatedAt) {
		return fmt.Errorf("revision retirement force prune deadline is invalid: %w", ErrInvalidArgument)
	}
	if r.CreatedAt.IsZero() || r.UpdatedAt.IsZero() {
		return fmt.Errorf("revision retirement timestamps are required: %w", ErrInvalidArgument)
	}
	if r.PrunedAt != nil {
		return fmt.Errorf("new revision retirement cannot be pruned: %w", ErrInvalidArgument)
	}
	return nil
}

func (r *RevisionRetirement) NeedsAssignment() bool {
	return r != nil && r.State == appdeploy.RevisionRetirementStatePending
}

type RevisionRetirementRepo interface {
	data.AttachableTransactionalRepository[RevisionRetirementTxRepo]
	GetRuntime(ctx context.Context, ref RevisionRetirementRef) (*RevisionRetirement, error)
	ListByDeploymentIDs(ctx context.Context, environmentID uuid.UUID, deploymentIDs []uuid.UUID) ([]*RevisionRetirement, error)
	ListPendingDeploymentIDs(ctx context.Context, deploymentIDs []uuid.UUID) ([]uuid.UUID, error)
}

// RetirementPruneResult names the environments whose assignment revision a
// prune bumped, so the caller can converge the runners it released.
type RetirementPruneResult struct {
	Count          int
	EnvironmentIDs []uuid.UUID
}

type RevisionRetirementTxRepo interface {
	Create(ctx context.Context, retirement *RevisionRetirement) error
	PruneDue(ctx context.Context, now time.Time, limit int) (RetirementPruneResult, error)
}
