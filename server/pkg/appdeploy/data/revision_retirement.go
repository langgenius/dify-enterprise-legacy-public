package data

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entdeployment "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deployment"
	entrevision "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentrevision"
	entretirement "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/revisionretirement"
)

var _ biz.RevisionRetirementRepo = (*revisionRetirementRepo)(nil)
var _ basedata.AttachableTransactionalRepository[biz.RevisionRetirementTxRepo] = (*revisionRetirementRepo)(nil)

type revisionRetirementRepo struct {
	client      *enterprise_ent.Client
	transaction basedata.Transaction
	now         func() time.Time
}

func NewRevisionRetirementRepo(enterpriseClient basedata.EnterpriseClient) biz.RevisionRetirementRepo {
	return &revisionRetirementRepo{
		client: (*enterprise_ent.Client)(enterpriseClient),
		now:    func() time.Time { return time.Now().UTC() },
	}
}

func (r *revisionRetirementRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.RevisionRetirementTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("start revision retirement transaction: %w", err)
	}
	return &revisionRetirementRepo{client: tx.Client(), transaction: tx, now: r.now}, nil
}

func (r *revisionRetirementRepo) GetTx() basedata.Transaction {
	return r.transaction
}

func (r *revisionRetirementRepo) Unwrap() biz.RevisionRetirementTxRepo {
	return r
}

func (r *revisionRetirementRepo) AttachTx(tx basedata.Transaction) (basedata.AttachableTransactionalRepository[biz.RevisionRetirementTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	return basedata.AttachEntTx(tx, func(entTx *enterprise_ent.Tx) biz.RevisionRetirementTxRepo {
		return &revisionRetirementRepo{client: entTx.Client(), transaction: entTx, now: r.now}
	})
}

func (r *revisionRetirementRepo) Create(ctx context.Context, retirement *biz.RevisionRetirement) error {
	if err := retirement.Validate(); err != nil {
		return err
	}
	revisionExists, err := r.client.DeploymentRevision.Query().
		Where(
			entrevision.ID(retirement.RevisionID),
			entrevision.DeploymentID(retirement.DeploymentID),
		).
		Exist(ctx)
	if err != nil {
		return fmt.Errorf("check retired deployment revision: %w", err)
	}
	if !revisionExists {
		return biz.ErrRevisionNotFound
	}
	deploymentExists, err := r.client.Deployment.Query().
		Where(entdeployment.ID(retirement.DeploymentID)).
		Exist(ctx)
	if err != nil {
		return fmt.Errorf("check retirement deployment: %w", err)
	}
	if !deploymentExists {
		return biz.ErrDeploymentNotFound
	}
	_, err = r.client.RevisionRetirement.Create().
		SetID(retirement.ID).
		SetDeploymentID(retirement.DeploymentID).
		SetRevisionID(retirement.RevisionID).
		SetAssignmentGeneration(retirement.AssignmentGeneration).
		SetState(retirement.State).
		SetForcePruneAt(retirement.ForcePruneAt.UTC()).
		SetCreatedAt(retirement.CreatedAt.UTC()).
		SetUpdatedAt(retirement.UpdatedAt.UTC()).
		Save(ctx)
	if err != nil {
		if enterprise_ent.IsConstraintError(err) {
			return biz.ErrDeploymentConflict
		}
		return fmt.Errorf("create revision retirement: %w", err)
	}
	return nil
}

func (r *revisionRetirementRepo) GetRuntime(
	ctx context.Context,
	ref biz.RevisionRetirementRef,
) (*biz.RevisionRetirement, error) {
	owned, err := r.client.Deployment.Query().
		Where(
			entdeployment.ID(ref.DeploymentID),
			entdeployment.TenantID(ref.TenantID),
			entdeployment.EnvironmentID(ref.EnvironmentID),
		).
		Exist(ctx)
	if err != nil {
		return nil, fmt.Errorf("check runtime retirement ref: %w", err)
	}
	if !owned {
		return nil, biz.ErrRevisionRetirementNotFound
	}
	row, err := r.client.RevisionRetirement.Query().
		Where(
			entretirement.DeploymentID(ref.DeploymentID),
			entretirement.RevisionID(ref.RevisionID),
			entretirement.AssignmentGeneration(ref.AssignmentGeneration),
			entretirement.StateEQ(appdeploy.RevisionRetirementStatePending),
		).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrRevisionRetirementNotFound
		}
		return nil, fmt.Errorf("get runtime revision retirement: %w", err)
	}
	return toRevisionRetirement(row), nil
}

func (r *revisionRetirementRepo) ListByDeploymentIDs(
	ctx context.Context,
	environmentID uuid.UUID,
	deploymentIDs []uuid.UUID,
) ([]*biz.RevisionRetirement, error) {
	if environmentID == uuid.Nil {
		return nil, biz.ErrInvalidArgument
	}
	deploymentIDs = uniqueUUIDs(deploymentIDs)
	if len(deploymentIDs) == 0 {
		return nil, nil
	}
	ownedIDs, err := r.client.Deployment.Query().
		Where(
			entdeployment.EnvironmentID(environmentID),
			entdeployment.IDIn(deploymentIDs...),
		).
		IDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("check retirement deployment ownership: %w", err)
	}
	if len(ownedIDs) != len(deploymentIDs) {
		return nil, biz.ErrDeploymentConflict
	}
	rows, err := r.client.RevisionRetirement.Query().
		Where(
			entretirement.DeploymentIDIn(deploymentIDs...),
			entretirement.StateEQ(appdeploy.RevisionRetirementStatePending),
		).
		Order(
			enterprise_ent.Asc(entretirement.FieldDeploymentID),
			enterprise_ent.Asc(entretirement.FieldAssignmentGeneration),
			enterprise_ent.Asc(entretirement.FieldRevisionID),
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list revision retirements: %w", err)
	}
	retirements := make([]*biz.RevisionRetirement, 0, len(rows))
	for _, row := range rows {
		retirements = append(retirements, toRevisionRetirement(row))
	}
	return retirements, nil
}

func (r *revisionRetirementRepo) ListPendingDeploymentIDs(
	ctx context.Context,
	deploymentIDs []uuid.UUID,
) ([]uuid.UUID, error) {
	deploymentIDs = uniqueUUIDs(deploymentIDs)
	if len(deploymentIDs) == 0 {
		return nil, nil
	}
	var rows []struct {
		DeploymentID uuid.UUID `json:"deployment_id"`
	}
	err := r.client.RevisionRetirement.Query().
		Where(
			entretirement.DeploymentIDIn(deploymentIDs...),
			entretirement.StateEQ(appdeploy.RevisionRetirementStatePending),
		).
		GroupBy(entretirement.FieldDeploymentID).
		Scan(ctx, &rows)
	if err != nil {
		return nil, fmt.Errorf("list pending revision retirement deployments: %w", err)
	}
	pending := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		pending = append(pending, row.DeploymentID)
	}
	return pending, nil
}

func (r *revisionRetirementRepo) PruneDue(
	ctx context.Context,
	now time.Time,
	limit int,
) (biz.RetirementPruneResult, error) {
	if now.IsZero() || limit <= 0 {
		return biz.RetirementPruneResult{}, biz.ErrInvalidArgument
	}
	due := entretirement.And(
		entretirement.StateEQ(appdeploy.RevisionRetirementStatePending),
		entretirement.ForcePruneAtLTE(now.UTC()),
	)
	rows, err := r.client.RevisionRetirement.Query().
		Where(due).
		Order(
			enterprise_ent.Asc(entretirement.FieldUpdatedAt),
			enterprise_ent.Asc(entretirement.FieldID),
		).
		Limit(limit).
		All(ctx)
	if err != nil {
		return biz.RetirementPruneResult{}, fmt.Errorf("list due revision retirements: %w", err)
	}
	if len(rows) == 0 {
		return biz.RetirementPruneResult{}, nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	n, err := r.client.RevisionRetirement.Update().
		Where(entretirement.IDIn(ids...), due).
		SetState(appdeploy.RevisionRetirementStatePruned).
		SetPrunedAt(now.UTC()).
		SetUpdatedAt(now.UTC()).
		Save(ctx)
	if err != nil {
		return biz.RetirementPruneResult{}, fmt.Errorf("prune due revision retirements: %w", err)
	}
	environmentIDs, err := r.bumpPrunedAssignments(ctx, rows)
	if err != nil {
		return biz.RetirementPruneResult{}, err
	}
	return biz.RetirementPruneResult{Count: n, EnvironmentIDs: environmentIDs}, nil
}

func (r *revisionRetirementRepo) bumpPrunedAssignments(
	ctx context.Context,
	retirements []*enterprise_ent.RevisionRetirement,
) ([]uuid.UUID, error) {
	deploymentIDs := make([]uuid.UUID, 0, len(retirements))
	for _, retirement := range retirements {
		deploymentIDs = append(deploymentIDs, retirement.DeploymentID)
	}
	deploymentIDs = uniqueUUIDs(deploymentIDs)
	if len(deploymentIDs) == 0 {
		return nil, nil
	}
	deployments, err := r.client.Deployment.Query().
		Where(entdeployment.IDIn(deploymentIDs...)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list pruned retirement deployments: %w", err)
	}
	environmentIDs := make([]uuid.UUID, 0, len(deployments))
	for _, deployment := range deployments {
		environmentIDs = append(environmentIDs, deployment.EnvironmentID)
	}
	environmentIDs = uniqueUUIDs(environmentIDs)
	for _, environmentID := range environmentIDs {
		if err := bumpAssignmentRevision(ctx, r.client, environmentID); err != nil {
			return nil, err
		}
	}
	return environmentIDs, nil
}

func toRevisionRetirement(row *enterprise_ent.RevisionRetirement) *biz.RevisionRetirement {
	if row == nil {
		return nil
	}
	return &biz.RevisionRetirement{
		ID:                   row.ID,
		DeploymentID:         row.DeploymentID,
		RevisionID:           row.RevisionID,
		AssignmentGeneration: row.AssignmentGeneration,
		State:                row.State,
		ForcePruneAt:         row.ForcePruneAt,
		PrunedAt:             row.PrunedAt,
		CreatedAt:            row.CreatedAt,
		UpdatedAt:            row.UpdatedAt,
	}
}
