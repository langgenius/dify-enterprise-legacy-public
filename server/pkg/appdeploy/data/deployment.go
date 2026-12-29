package data

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entdeployment "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deployment"
	entoperation "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentoperation"
	entrevision "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentrevision"
	entenvironment "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environment"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
	entretirement "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/revisionretirement"
	entrunner "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/runner"
	"github.com/langgenius/dify-enterprise/pkg/util/ptr"
)

var _ biz.DeploymentRepo = (*deploymentRepo)(nil)
var _ basedata.AttachableTransactionalRepository[biz.DeploymentTxRepo] = (*deploymentRepo)(nil)

type deploymentRepo struct {
	client      *enterprise_ent.Client
	difyClient  *dify_ent.Client
	transaction basedata.Transaction
}

func NewDeploymentRepo(enterpriseClient basedata.EnterpriseClient, difyClient basedata.DifyClient) biz.DeploymentRepo {
	return &deploymentRepo{
		client:     (*enterprise_ent.Client)(enterpriseClient),
		difyClient: (*dify_ent.Client)(difyClient),
	}
}

func (r *deploymentRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.DeploymentTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("start deployment transaction: %w", err)
	}
	return &deploymentRepo{client: tx.Client(), difyClient: r.difyClient, transaction: tx}, nil
}

func (r *deploymentRepo) GetTx() basedata.Transaction {
	return r.transaction
}

func (r *deploymentRepo) Unwrap() biz.DeploymentTxRepo {
	return r
}

func (r *deploymentRepo) AttachTx(tx basedata.Transaction) (basedata.AttachableTransactionalRepository[biz.DeploymentTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	return basedata.AttachEntTx(tx, func(entTx *enterprise_ent.Tx) biz.DeploymentTxRepo {
		return &deploymentRepo{client: entTx.Client(), difyClient: r.difyClient, transaction: entTx}
	})
}

func (r *deploymentRepo) Create(ctx context.Context, deployment *biz.Deployment) error {
	if deployment == nil ||
		deployment.ID == uuid.Nil ||
		deployment.TenantID == uuid.Nil ||
		deployment.AppID == uuid.Nil ||
		deployment.EnvironmentID == uuid.Nil {
		return biz.ErrInvalidArgument
	}
	_, err := r.client.Deployment.Create().
		SetID(deployment.ID).
		SetTenantID(deployment.TenantID).
		SetAppID(deployment.AppID).
		SetEnvironmentID(deployment.EnvironmentID).
		SetNillableServingRevisionID(deployment.ServingRevisionID).
		SetNillableCandidateRevisionID(deployment.CandidateRevisionID).
		SetAdmission(entdeployment.Admission(deployment.Admission)).
		SetGeneration(deployment.Generation).
		SetServingAssignmentRevision(deployment.ServingAssignmentRevision).
		SetIsolatedCPU(deployment.IsolatedCPU).
		SetNillableMaxMemoryMib(deployment.MaxMemoryMiB).
		SetCreatedAt(deployment.CreatedAt).
		SetUpdatedAt(deployment.UpdatedAt).
		Save(ctx)
	if err != nil {
		if enterprise_ent.IsConstraintError(err) {
			return biz.ErrDeploymentConflict
		}
		return fmt.Errorf("create deployment: %w", err)
	}
	return nil
}

func (r *deploymentRepo) queryByRef(ctx context.Context, ref biz.DeploymentRef) (*enterprise_ent.Deployment, error) {
	return r.client.Deployment.Query().
		Where(
			entdeployment.TenantID(ref.TenantID),
			entdeployment.AppID(ref.AppID),
			entdeployment.EnvironmentID(ref.EnvironmentID),
		).
		Only(ctx)
}

func (r *deploymentRepo) GetInEnvironment(
	ctx context.Context,
	environmentID, deploymentID uuid.UUID,
) (*biz.Deployment, error) {
	row, err := r.client.Deployment.Query().
		Where(entdeployment.ID(deploymentID), entdeployment.EnvironmentID(environmentID)).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrDeploymentNotFound
		}
		return nil, fmt.Errorf("get deployment in environment: %w", err)
	}
	return toDeployment(row), nil
}

func (r *deploymentRepo) GetByRef(ctx context.Context, ref biz.DeploymentRef) (*biz.Deployment, error) {
	row, err := r.queryByRef(ctx, ref)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrDeploymentNotFound
		}
		return nil, fmt.Errorf("get deployment by ref: %w", err)
	}
	return toDeployment(row), nil
}

func (r *deploymentRepo) Get(ctx context.Context, id uuid.UUID) (*biz.Deployment, error) {
	return r.get(ctx, id, false)
}

func (r *deploymentRepo) GetForUpdate(ctx context.Context, id uuid.UUID) (*biz.Deployment, error) {
	return r.get(ctx, id, true)
}

func (r *deploymentRepo) GetForUpdateInEnvironment(
	ctx context.Context,
	environmentID, deploymentID uuid.UUID,
) (*biz.Deployment, error) {
	_, err := r.client.Environment.Query().
		Where(entenvironment.ID(environmentID)).
		Where(func(selector *entsql.Selector) { lockSelector(selector) }).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrDeploymentNotFound
		}
		return nil, fmt.Errorf("lock deployment environment: %w", err)
	}
	row, err := r.client.Deployment.Query().
		Where(entdeployment.ID(deploymentID), entdeployment.EnvironmentID(environmentID)).
		Where(func(selector *entsql.Selector) { lockSelector(selector) }).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrDeploymentNotFound
		}
		return nil, fmt.Errorf("lock deployment in environment: %w", err)
	}
	return toDeployment(row), nil
}

func (r *deploymentRepo) get(ctx context.Context, id uuid.UUID, forUpdate bool) (*biz.Deployment, error) {
	query := r.client.Deployment.Query().Where(entdeployment.ID(id))
	if forUpdate {
		query.Where(func(selector *entsql.Selector) { lockSelector(selector) })
	}
	row, err := query.Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrDeploymentNotFound
		}
		return nil, fmt.Errorf("get deployment: %w", err)
	}
	return toDeployment(row), nil
}

func (r *deploymentRepo) ListByApp(ctx context.Context, tenantID, appID uuid.UUID) ([]*biz.Deployment, error) {
	rows, err := r.client.Deployment.Query().
		Where(entdeployment.TenantID(tenantID), entdeployment.AppID(appID)).
		Order(enterprise_ent.Asc(entdeployment.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list deployments by app: %w", err)
	}
	return toDeployments(rows), nil
}

func (r *deploymentRepo) ListByApps(ctx context.Context, tenantIDs, appIDs []uuid.UUID) ([]*biz.Deployment, error) {
	if len(appIDs) == 0 {
		return nil, nil
	}
	// The tenant leads the unique index; app ids alone would scan the table.
	rows, err := r.client.Deployment.Query().
		Where(entdeployment.TenantIDIn(tenantIDs...), entdeployment.AppIDIn(appIDs...)).
		Order(enterprise_ent.Asc(entdeployment.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list deployments by apps: %w", err)
	}
	return toDeployments(rows), nil
}

func (r *deploymentRepo) ListByEnvironment(ctx context.Context, environmentID uuid.UUID) ([]*biz.Deployment, error) {
	rows, err := r.client.Deployment.Query().
		Where(entdeployment.EnvironmentID(environmentID)).
		Order(enterprise_ent.Asc(entdeployment.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list deployments by environment: %w", err)
	}
	return toDeployments(rows), nil
}

func (r *deploymentRepo) ListAll(ctx context.Context) ([]*biz.Deployment, error) {
	rows, err := r.client.Deployment.Query().
		Order(enterprise_ent.Asc(entdeployment.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all deployments: %w", err)
	}
	return toDeployments(rows), nil
}

func (r *deploymentRepo) DeleteByEnvironment(ctx context.Context, environmentID uuid.UUID) error {
	ids, err := r.client.Deployment.Query().
		Where(entdeployment.EnvironmentID(environmentID)).
		IDs(ctx)
	if err != nil {
		return fmt.Errorf("list deployments for deletion: %w", err)
	}
	if len(ids) == 0 {
		return nil
	}
	hasRevisions, err := r.client.DeploymentRevision.Query().
		Where(entrevision.DeploymentIDIn(ids...)).
		Exist(ctx)
	if err != nil {
		return fmt.Errorf("check deployment revisions before deletion: %w", err)
	}
	if hasRevisions {
		return fmt.Errorf("delete deployment with revisions: %w", biz.ErrDeploymentConflict)
	}
	if _, err := r.client.RevisionRetirement.Delete().
		Where(entretirement.DeploymentIDIn(ids...)).
		Exec(ctx); err != nil {
		return fmt.Errorf("delete revision retirements by environment: %w", err)
	}
	if _, err := r.client.Deployment.Delete().
		Where(entdeployment.IDIn(ids...)).
		Exec(ctx); err != nil {
		return fmt.Errorf("delete deployments by environment: %w", err)
	}
	return nil
}

func (r *deploymentRepo) PurgeInactive(ctx context.Context, limit int) (int, error) {
	if r.transaction == nil || limit <= 0 {
		return 0, biz.ErrInvalidArgument
	}
	rows, err := r.client.Deployment.Query().
		Where(purgeableDeployment()).
		Order(enterprise_ent.Asc(entdeployment.FieldUpdatedAt), enterprise_ent.Asc(entdeployment.FieldID)).
		Limit(limit).
		All(ctx)
	if err != nil {
		return 0, fmt.Errorf("list inactive deployments: %w", err)
	}
	if len(rows) == 0 {
		return 0, nil
	}

	deploymentIDs := make([]uuid.UUID, 0, len(rows))
	environmentIDs := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		deploymentIDs = append(deploymentIDs, row.ID)
		environmentIDs = append(environmentIDs, row.EnvironmentID)
	}
	if _, err := r.client.Environment.Query().
		Where(entenvironment.IDIn(uniqueUUIDs(environmentIDs)...)).
		Order(enterprise_ent.Asc(entenvironment.FieldID)).
		Where(func(selector *entsql.Selector) { lockSelector(selector) }).
		IDs(ctx); err != nil {
		return 0, fmt.Errorf("lock inactive deployment environments: %w", err)
	}
	rows, err = r.client.Deployment.Query().
		Where(
			entdeployment.IDIn(deploymentIDs...),
			purgeableDeployment(),
		).
		Order(enterprise_ent.Asc(entdeployment.FieldID)).
		All(ctx)
	if err != nil {
		return 0, fmt.Errorf("reload inactive deployments: %w", err)
	}
	if len(rows) == 0 {
		return 0, nil
	}

	purgeIDs := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		purgeIDs = append(purgeIDs, row.ID)
	}

	revisionIDs, err := r.client.DeploymentRevision.Query().
		Where(entrevision.DeploymentIDIn(purgeIDs...)).
		Order(enterprise_ent.Asc(entrevision.FieldID)).
		IDs(ctx)
	if err != nil {
		return 0, fmt.Errorf("list inactive deployment revisions: %w", err)
	}
	if err := deleteRevisionsByIDs(ctx, r.client, revisionIDs); err != nil {
		return 0, err
	}
	if _, err := r.client.RevisionRetirement.Delete().
		Where(entretirement.DeploymentIDIn(purgeIDs...)).
		Exec(ctx); err != nil {
		return 0, fmt.Errorf("delete inactive deployment retirements: %w", err)
	}
	if _, err := r.client.Runner.Delete().
		Where(
			entrunner.OwnerTypeEQ(entrunner.OwnerTypeDeployment),
			entrunner.OwnerIDIn(purgeIDs...),
		).
		Exec(ctx); err != nil {
		return 0, fmt.Errorf("delete inactive deployment runners: %w", err)
	}
	deleted, err := r.client.Deployment.Delete().
		Where(
			entdeployment.IDIn(purgeIDs...),
			entdeployment.ServingRevisionIDIsNil(),
			entdeployment.CandidateRevisionIDIsNil(),
			entdeployment.AdmissionEQ(entdeployment.AdmissionOPEN),
		).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete inactive deployments: %w", err)
	}
	if deleted != len(purgeIDs) {
		return 0, biz.ErrDeploymentConflict
	}
	return deleted, nil
}

func purgeableDeployment() predicate.Deployment {
	return func(deployment *entsql.Selector) {
		activeOperation := entsql.Table(entoperation.Table).As("active_operation")
		activeRetirement := entsql.Table(entretirement.Table).As("active_retirement")
		deployment.Where(entsql.And(
			entsql.IsNull(deployment.C(entdeployment.FieldServingRevisionID)),
			entsql.IsNull(deployment.C(entdeployment.FieldCandidateRevisionID)),
			entsql.EQ(deployment.C(entdeployment.FieldAdmission), entdeployment.AdmissionOPEN),
			entsql.NotExists(
				entsql.Select(activeOperation.C(entoperation.FieldID)).
					From(activeOperation).
					Where(entsql.And(
						entsql.ColumnsEQ(activeOperation.C(entoperation.FieldTenantID), deployment.C(entdeployment.FieldTenantID)),
						entsql.ColumnsEQ(activeOperation.C(entoperation.FieldAppID), deployment.C(entdeployment.FieldAppID)),
						entsql.ColumnsEQ(activeOperation.C(entoperation.FieldEnvironmentID), deployment.C(entdeployment.FieldEnvironmentID)),
						entsql.In(
							activeOperation.C(entoperation.FieldStatus),
							entoperation.StatusProcessing,
							entoperation.StatusDeploying,
						),
					)),
			),
			entsql.NotExists(
				entsql.Select(activeRetirement.C(entretirement.FieldID)).
					From(activeRetirement).
					Where(entsql.And(
						entsql.ColumnsEQ(activeRetirement.C(entretirement.FieldDeploymentID), deployment.C(entdeployment.FieldID)),
						entsql.NEQ(activeRetirement.C(entretirement.FieldState), appdeploy.RevisionRetirementStatePruned),
					)),
			),
		))
	}
}

// ListRecoveryTargets pages the operations that are still in flight, oldest
// first, and resolves each to the deployment it belongs to. The keyset is the
// operation's own (requested_at, id): a page is asked for by the position the
// previous one stopped at, never by an offset, so rows the scan could not
// settle do not shift or re-serve the rows behind them.
func (r *deploymentRepo) ListRecoveryTargets(
	ctx context.Context,
	scan biz.DeploymentRecoveryScan,
) ([]biz.DeploymentRecoveryTarget, error) {
	if scan.ProcessingBefore.IsZero() || scan.Limit <= 0 {
		return nil, biz.ErrInvalidArgument
	}
	query := r.client.DeploymentOperation.Query().
		Where(
			entoperation.Or(
				entoperation.And(
					entoperation.StatusEQ(entoperation.StatusProcessing),
					entoperation.RequestedAtLTE(persistedTime(scan.ProcessingBefore)),
				),
				entoperation.StatusEQ(entoperation.StatusDeploying),
			),
		)
	if after := scan.After; after != nil {
		requestedAt := persistedTime(after.ProcessingAt)
		query.Where(entoperation.Or(
			entoperation.RequestedAtGT(requestedAt),
			entoperation.And(
				entoperation.RequestedAt(requestedAt),
				entoperation.IDGT(after.OperationID),
			),
		))
	}
	rows, err := query.
		Order(
			enterprise_ent.Asc(entoperation.FieldRequestedAt),
			enterprise_ent.Asc(entoperation.FieldID),
		).
		Limit(scan.Limit).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list deployment recovery targets: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	deploymentIDs, err := r.deploymentIDsByRef(ctx, rows)
	if err != nil {
		return nil, err
	}
	targets := make([]biz.DeploymentRecoveryTarget, 0, len(rows))
	for _, row := range rows {
		target := biz.DeploymentRecoveryTarget{
			OperationID:  row.ID,
			ProcessingAt: row.RequestedAt.UTC(),
		}
		if id, ok := deploymentIDs[operationRef(row)]; ok {
			target.DeploymentID = &id
		}
		targets = append(targets, target)
	}
	return targets, nil
}

// deploymentIDsByRef answers a whole page in one query. An operation without a
// deployment is a real outcome, not an error: the request was recorded before
// the transaction that would have created the row.
func (r *deploymentRepo) deploymentIDsByRef(
	ctx context.Context,
	operations []*enterprise_ent.DeploymentOperation,
) (map[biz.DeploymentRef]uuid.UUID, error) {
	refs := make(map[biz.DeploymentRef]struct{}, len(operations))
	predicates := make([]predicate.Deployment, 0, len(operations))
	for _, operation := range operations {
		ref := operationRef(operation)
		if _, seen := refs[ref]; seen {
			continue
		}
		refs[ref] = struct{}{}
		predicates = append(predicates, entdeployment.And(
			entdeployment.TenantID(ref.TenantID),
			entdeployment.AppID(ref.AppID),
			entdeployment.EnvironmentID(ref.EnvironmentID),
		))
	}
	rows, err := r.client.Deployment.Query().
		Where(entdeployment.Or(predicates...)).
		Select(
			entdeployment.FieldID,
			entdeployment.FieldTenantID,
			entdeployment.FieldAppID,
			entdeployment.FieldEnvironmentID,
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("resolve deployments of recovery targets: %w", err)
	}
	byRef := make(map[biz.DeploymentRef]uuid.UUID, len(rows))
	for _, row := range rows {
		byRef[biz.DeploymentRef{
			TenantID:      row.TenantID,
			AppID:         row.AppID,
			EnvironmentID: row.EnvironmentID,
		}] = row.ID
	}
	return byRef, nil
}

func operationRef(operation *enterprise_ent.DeploymentOperation) biz.DeploymentRef {
	return biz.DeploymentRef{
		TenantID:      operation.TenantID,
		AppID:         operation.AppID,
		EnvironmentID: operation.EnvironmentID,
	}
}

func (r *deploymentRepo) AdmitCandidate(
	ctx context.Context,
	cmd biz.AdmitCandidateCmd,
	licenseCPULimit appdeploy.MilliCPU,
) error {
	from, to, err := cmd.Validate()
	if err != nil {
		return err
	}
	if !licenseCPULimit.Valid() {
		return fmt.Errorf("license cpu limit must be positive: %w", biz.ErrInvalidArgument)
	}
	candidateRevisionID := *to.CandidateRevisionID
	deployment, err := r.client.Deployment.Get(ctx, cmd.DeploymentID)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrDeploymentNotFound
		}
		return fmt.Errorf("get deployment environment: %w", err)
	}
	candidateRow, err := r.client.DeploymentRevision.Query().
		Where(
			entrevision.ID(candidateRevisionID),
			entrevision.DeploymentID(cmd.DeploymentID),
		).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrRevisionNotFound
		}
		return fmt.Errorf("get candidate revision: %w", err)
	}
	candidateRevision, err := toDeploymentRevision(candidateRow)
	if err != nil {
		return fmt.Errorf("map candidate revision: %w", err)
	}
	if candidateRevision.IsUndeploy() {
		if candidateRevision.Status != appdeploy.RevisionStatusReady {
			return biz.ErrRevisionNotFound
		}
	} else if !completeDeploymentTarget(candidateRevision.Target) || candidateRevision.Status != appdeploy.RevisionStatusPreparing {
		return biz.ErrRevisionNotFound
	}
	environment, err := r.client.Environment.Query().
		Where(
			entenvironment.ID(deployment.EnvironmentID),
			entenvironment.StatusEQ(appdeploy.EnvironmentStatusReady),
			entenvironment.Version(cmd.ExpectedEnvironmentVersion),
			func(selector *entsql.Selector) { lockSelector(selector) },
		).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrEnvironmentNotReady
		}
		return fmt.Errorf("lock deployment environment: %w", err)
	}
	// A claim that begins an occupancy is the moment new capacity is handed
	// out, so it is admitted here; one that merely replaces a revision was
	// counted when it started serving, so a full pool never stops a running app
	// from shipping a fix. In an isolated environment both quota levels apply;
	// a shared one divides nothing, but its deployments still answer to the
	// license.
	//
	// The deployment is re-read because the row above was read before the lock,
	// and an allocation that committed in between would leave this admitting
	// the old, smaller share while the new one starts being held.
	locked, err := r.client.Deployment.Get(ctx, cmd.DeploymentID)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrDeploymentNotFound
		}
		return fmt.Errorf("re-read deployment under environment lock: %w", err)
	}
	lockedDeployment := toDeployment(locked)
	lockedState := lockedDeployment.ControlState()
	if !lockedState.Equal(from) {
		return biz.ErrDeploymentConflict
	}
	if !lockedDeployment.OccupiesPool() {
		if biz.EnvironmentDividesCPUPool(environment.Mode) {
			if _, err := admitShare(
				ctx, r.client, environment, locked, locked.IsolatedCPU, licenseCPULimit,
			); err != nil {
				return err
			}
		} else if err := admitLicense(ctx, r.client, licenseCPULimit); err != nil {
			return err
		}
	}
	applied, err := r.casControlState(ctx, cmd.DeploymentID, from, to, "set candidate revision")
	if err != nil {
		return err
	}
	if !applied {
		return biz.ErrDeploymentConflict
	}
	return bumpAssignmentRevision(ctx, r.client, lockedDeployment.EnvironmentID)
}

func completeDeploymentTarget(target *biz.DeploymentTarget) bool {
	return target != nil &&
		target.ArtifactID != uuid.Nil &&
		target.SourceVersionID != uuid.Nil &&
		target.Kind.Valid()
}

func (r *deploymentRepo) ApplyTransition(
	ctx context.Context,
	deploymentID uuid.UUID,
	transition biz.DeploymentTransition,
	sub biz.SubTransitions,
) (bool, error) {
	if deploymentID == uuid.Nil {
		return false, biz.ErrInvalidArgument
	}
	if sub.SucceedRevision != nil && sub.FailRevision != nil {
		return false, biz.ErrInvalidArgument
	}
	from, to, err := transition.States()
	if err != nil {
		return false, err
	}
	changesAssignment := !pointerEqual(from.ServingRevisionID, to.ServingRevisionID) ||
		!pointerEqual(from.CandidateRevisionID, to.CandidateRevisionID)
	environmentID, err := r.environmentIDOf(ctx, deploymentID)
	if err != nil {
		return false, err
	}
	if !pointerEqual(from.ServingRevisionID, to.ServingRevisionID) {
		lockEnvironment := r.lockReadyEnvironment
		if to.ServingRevisionID == nil {
			lockEnvironment = r.lockEnvironment
		}
		if err := lockEnvironment(ctx, environmentID); err != nil {
			return false, err
		}
	}
	applied, err := r.casControlState(ctx, deploymentID, from, to, "apply deployment transition")
	if err != nil {
		return false, err
	}
	if !applied {
		return false, nil
	}
	if sub.SucceedRevision != nil {
		if err := (&revisionRepo{client: r.client}).Succeed(ctx, *sub.SucceedRevision); err != nil {
			return false, err
		}
	}
	if sub.FailRevision != nil {
		if err := (&revisionRepo{client: r.client}).Fail(ctx, *sub.FailRevision); err != nil {
			return false, err
		}
	}
	if sub.FinalizeOperation != nil {
		if err := r.finalizeOperation(ctx, *sub.FinalizeOperation); err != nil {
			return false, err
		}
	}
	if sub.CreateRetirement != nil {
		retirements := &revisionRetirementRepo{
			client: r.client,
			now:    func() time.Time { return time.Now().UTC() },
		}
		if err := retirements.Create(ctx, sub.CreateRetirement); err != nil {
			return false, err
		}
	}
	if changesAssignment {
		if err := bumpAssignmentRevision(ctx, r.client, environmentID); err != nil {
			return false, err
		}
	}
	if sub.RecordServingAssignmentRevision {
		if err := r.recordServingAssignmentRevision(ctx, deploymentID, environmentID); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (r *deploymentRepo) LoadLifecycleSnapshot(ctx context.Context, deploymentID uuid.UUID) (biz.LifecycleSnapshot, error) {
	if deploymentID == uuid.Nil {
		return biz.LifecycleSnapshot{}, biz.ErrInvalidArgument
	}
	deployment, err := r.Get(ctx, deploymentID)
	if err != nil {
		return biz.LifecycleSnapshot{}, err
	}
	return r.lifecycleSnapshot(ctx, deployment)
}

func (r *deploymentRepo) LoadLifecycleSnapshotInEnvironment(
	ctx context.Context,
	environmentID, deploymentID uuid.UUID,
) (biz.LifecycleSnapshot, error) {
	if environmentID == uuid.Nil || deploymentID == uuid.Nil {
		return biz.LifecycleSnapshot{}, biz.ErrInvalidArgument
	}
	deployment, err := r.GetInEnvironment(ctx, environmentID, deploymentID)
	if err != nil {
		return biz.LifecycleSnapshot{}, err
	}
	return r.lifecycleSnapshot(ctx, deployment)
}

func (r *deploymentRepo) lifecycleSnapshot(
	ctx context.Context,
	deployment *biz.Deployment,
) (biz.LifecycleSnapshot, error) {
	snapshot := biz.LifecycleSnapshot{Ref: deployment.Ref(), Control: deployment.ControlState()}
	if deployment.CandidateRevisionID != nil {
		row, err := r.client.DeploymentRevision.Query().
			Where(
				entrevision.ID(*deployment.CandidateRevisionID),
				entrevision.DeploymentID(deployment.ID),
			).
			Only(ctx)
		if err != nil && !basedata.IsNotFound(err) {
			return biz.LifecycleSnapshot{}, fmt.Errorf("get candidate revision for snapshot: %w", err)
		}
		if row != nil {
			candidate, err := toDeploymentRevision(row)
			if err != nil {
				return biz.LifecycleSnapshot{}, fmt.Errorf("map candidate revision for snapshot: %w", err)
			}
			snapshot.Candidate = candidate
		}
	}
	operation, err := r.snapshotOperation(ctx, deployment, snapshot.Candidate)
	if err != nil {
		return biz.LifecycleSnapshot{}, err
	}
	snapshot.Operation = operation
	return snapshot, nil
}

// snapshotOperation reads the operation the classifiers judge: the candidate's
// own operation when a candidate row exists, and otherwise the most recent
// non-terminal operation of the deployment's ref, which is what R9 repairs.
func (r *deploymentRepo) snapshotOperation(
	ctx context.Context,
	deployment *biz.Deployment,
	candidate *biz.DeploymentRevision,
) (*biz.DeploymentOperation, error) {
	if candidate != nil {
		row, err := r.client.DeploymentOperation.Get(ctx, candidate.OperationID)
		if err != nil {
			if basedata.IsNotFound(err) {
				return nil, nil
			}
			return nil, fmt.Errorf("get candidate operation for snapshot: %w", err)
		}
		return toDeploymentOperation(row), nil
	}
	row, err := r.client.DeploymentOperation.Query().
		Where(
			entoperation.TenantID(deployment.TenantID),
			entoperation.AppID(deployment.AppID),
			entoperation.EnvironmentID(deployment.EnvironmentID),
			entoperation.StatusIn(entoperation.StatusProcessing, entoperation.StatusDeploying),
		).
		Order(
			enterprise_ent.Desc(entoperation.FieldRequestedAt),
			enterprise_ent.Desc(entoperation.FieldID),
		).
		First(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("get active operation for snapshot: %w", err)
	}
	return toDeploymentOperation(row), nil
}

func (r *deploymentRepo) environmentIDOf(ctx context.Context, deploymentID uuid.UUID) (uuid.UUID, error) {
	row, err := r.client.Deployment.Query().
		Where(entdeployment.ID(deploymentID)).
		Select(entdeployment.FieldEnvironmentID).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return uuid.Nil, biz.ErrDeploymentNotFound
		}
		return uuid.Nil, fmt.Errorf("get deployment environment for transition: %w", err)
	}
	return row.EnvironmentID, nil
}

func (r *deploymentRepo) lockReadyEnvironment(ctx context.Context, environmentID uuid.UUID) error {
	_, err := r.client.Environment.Query().
		Where(
			entenvironment.ID(environmentID),
			entenvironment.StatusEQ(appdeploy.EnvironmentStatusReady),
			func(selector *entsql.Selector) { lockSelector(selector) },
		).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrEnvironmentNotReady
		}
		return fmt.Errorf("lock deployment environment for transition: %w", err)
	}
	return nil
}

func (r *deploymentRepo) lockEnvironment(ctx context.Context, environmentID uuid.UUID) error {
	_, err := r.client.Environment.Query().
		Where(
			entenvironment.ID(environmentID),
			func(selector *entsql.Selector) { lockSelector(selector) },
		).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrEnvironmentNotFound
		}
		return fmt.Errorf("lock deployment environment for undeploy: %w", err)
	}
	return nil
}

func (r *deploymentRepo) finalizeOperation(ctx context.Context, finalization biz.OperationFinalization) error {
	operations := &deploymentOperationRepo{client: r.client}
	cmd := biz.FinalizeDeploymentOperationCmd{
		ID:          finalization.OperationID,
		Failure:     finalization.Failure,
		FinalizedAt: finalization.FinalizedAt,
	}
	if finalization.Failure != nil {
		return operations.Fail(ctx, cmd)
	}
	return operations.Succeed(ctx, cmd)
}

func (r *deploymentRepo) recordServingAssignmentRevision(
	ctx context.Context,
	deploymentID, environmentID uuid.UUID,
) error {
	environment, err := r.client.Environment.Query().
		Where(entenvironment.ID(environmentID)).
		Select(entenvironment.FieldAssignmentRevision).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrEnvironmentNotFound
		}
		return fmt.Errorf("get environment assignment revision: %w", err)
	}
	n, err := r.client.Deployment.Update().
		Where(entdeployment.ID(deploymentID)).
		SetServingAssignmentRevision(environment.AssignmentRevision).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("record serving assignment revision: %w", err)
	}
	if n == 0 {
		return biz.ErrDeploymentNotFound
	}
	return nil
}

// casControlState swaps the whole control state, and only from the state the
// transition was built on: the predicate names every field, so a row changed
// by a concurrent writer matches nothing and n is zero.
func (r *deploymentRepo) casControlState(
	ctx context.Context,
	deploymentID uuid.UUID,
	from, to biz.DeploymentControlState,
	operation string,
) (bool, error) {
	update := r.client.Deployment.Update().
		Where(deploymentControlStatePredicates(deploymentID, from)...).
		SetAdmission(entdeployment.Admission(to.Admission)).
		SetGeneration(to.Generation).
		SetUpdatedAt(time.Now().UTC())
	if to.ServingRevisionID == nil {
		update.ClearServingRevisionID()
	} else {
		update.SetServingRevisionID(*to.ServingRevisionID)
	}
	if to.CandidateRevisionID == nil {
		update.ClearCandidateRevisionID()
	} else {
		update.SetCandidateRevisionID(*to.CandidateRevisionID)
	}
	n, err := update.Save(ctx)
	if err != nil {
		return false, fmt.Errorf("%s: %w", operation, err)
	}
	return n != 0, nil
}

func deploymentControlStatePredicates(
	deploymentID uuid.UUID,
	state biz.DeploymentControlState,
) []predicate.Deployment {
	return []predicate.Deployment{
		entdeployment.ID(deploymentID),
		expectedServingRevision(state.ServingRevisionID),
		expectedCandidateRevision(state.CandidateRevisionID),
		entdeployment.AdmissionEQ(entdeployment.Admission(state.Admission)),
		entdeployment.Generation(state.Generation),
	}
}

func expectedServingRevision(revisionID *uuid.UUID) predicate.Deployment {
	if revisionID == nil {
		return entdeployment.ServingRevisionIDIsNil()
	}
	return entdeployment.ServingRevisionID(*revisionID)
}

func expectedCandidateRevision(revisionID *uuid.UUID) predicate.Deployment {
	if revisionID == nil {
		return entdeployment.CandidateRevisionIDIsNil()
	}
	return entdeployment.CandidateRevisionID(*revisionID)
}

func toDeployments(rows []*enterprise_ent.Deployment) []*biz.Deployment {
	items := make([]*biz.Deployment, 0, len(rows))
	for _, row := range rows {
		items = append(items, toDeployment(row))
	}
	return items
}

func toDeployment(row *enterprise_ent.Deployment) *biz.Deployment {
	return &biz.Deployment{
		ID:                        row.ID,
		TenantID:                  row.TenantID,
		AppID:                     row.AppID,
		EnvironmentID:             row.EnvironmentID,
		ServingRevisionID:         ptr.Clone(row.ServingRevisionID),
		CandidateRevisionID:       ptr.Clone(row.CandidateRevisionID),
		Admission:                 biz.AdmissionState(row.Admission),
		Generation:                row.Generation,
		ServingAssignmentRevision: row.ServingAssignmentRevision,
		IsolatedCPU:               row.IsolatedCPU,
		MaxMemoryMiB:              ptr.Clone(row.MaxMemoryMib),
		ServingReport:             toServingReport(row),
		CreatedAt:                 row.CreatedAt.UTC(),
		UpdatedAt:                 row.UpdatedAt.UTC(),
	}
}

func toServingReport(row *enterprise_ent.Deployment) *biz.DeploymentServingObservation {
	if row.ServingReportRevisionID == nil {
		return nil
	}
	report := &biz.DeploymentServingObservation{
		RevisionID:   *row.ServingReportRevisionID,
		Residency:    biz.RevisionResidency(row.ServingReportResidency),
		FailureStage: row.ServingReportFailureStage,
		Message:      row.ServingReportMessage,
	}
	if row.ServingReportedAt != nil {
		report.ReportedAt = row.ServingReportedAt.UTC()
	}
	return report
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	cloned := value.UTC()
	return &cloned
}

// SetResourcesWithinEnvironmentPool allocates a deployment's share of its
// environment's CPU pool.
//
// This is the second level of a two-level quota. The first level keeps the sum
// of environment pools inside the license and is guarded globally; this one
// bounds a single environment's deployments by that environment's pool, and so
// only ever locks the one environment row -- two administrators editing
// different environments never contend. A raise consults the license as well,
// unlocked; see admitShare.
//
// The bound holds for allocation, not for creation: a new deployment is inserted
// at the default share without taking this lock, so deploying
// enough apps into a small pool can push the sum past it. That is deliberate —
// failing a deploy is the wrong way to report a capacity problem, and CPU is
// compressible — but it means the sum is an allocation budget, not an invariant
// the database enforces.
//
// The environment row is the serialisation point for both directions: shrinking
// a pool locks the same row before summing its deployments, so a pool and its
// contents cannot be changed into disagreement.
//
// The environment is named as well as the deployment so a deployment reached
// through the wrong environment's path is refused here, under the same lock that
// validates the sum, rather than by an unsynchronised read beforehand.
func (r *deploymentRepo) SetResourcesWithinEnvironmentPool(
	ctx context.Context,
	cmd biz.AllocateDeploymentResourcesCmd,
	licenseCPULimit appdeploy.MilliCPU,
) (*biz.DeploymentResourceAllocation, error) {
	if cmd.EnvironmentID == uuid.Nil || cmd.DeploymentID == uuid.Nil || !cmd.IsolatedCPU.Valid() {
		return nil, biz.ErrInvalidArgument
	}
	environment, err := lockEnvironmentRow(ctx, r.client, cmd.EnvironmentID)
	if err != nil {
		return nil, err
	}
	// Sizing a runner in an environment being torn down races the cascade that
	// is deleting it, and every read path already refuses to show one.
	if environment.Status == appdeploy.EnvironmentStatusDeleting {
		return nil, biz.ErrEnvironmentNotFound
	}
	if !biz.EnvironmentDividesCPUPool(environment.Mode) {
		return nil, biz.ErrDeploymentCPUNotApplicable
	}
	current, err := r.client.Deployment.Get(ctx, cmd.DeploymentID)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrDeploymentNotFound
		}
		return nil, fmt.Errorf("load deployment: %w", err)
	}
	if current.EnvironmentID != cmd.EnvironmentID {
		return nil, biz.ErrDeploymentNotFound
	}
	siblings, err := admitShare(ctx, r.client, environment, current, cmd.IsolatedCPU, licenseCPULimit)
	if err != nil {
		return nil, err
	}
	// The request carries a whole runner spec, so an absent ceiling is a choice:
	// it means none, and the runner falls back to the size its CPU implies.
	update := r.client.Deployment.UpdateOneID(cmd.DeploymentID).SetIsolatedCPU(cmd.IsolatedCPU)
	if cmd.MaxMemoryMiB != nil {
		update.SetMaxMemoryMib(*cmd.MaxMemoryMiB)
	} else {
		update.ClearMaxMemoryMib()
	}
	row, err := update.Save(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrDeploymentNotFound
		}
		return nil, fmt.Errorf("update deployment cpu: %w", err)
	}
	// Both totals come from inside the lock that just validated them, so what the
	// caller reports is the state the check actually saw.
	return &biz.DeploymentResourceAllocation{
		Deployment: toDeployment(row),
		Allocated:  siblings + cmd.IsolatedCPU,
		Pool:       environment.CPUPool,
	}, nil
}

func (r *deploymentRepo) RecordServingObservations(
	ctx context.Context,
	environmentID uuid.UUID,
	reportedAt time.Time,
	reports []biz.ServingObservation,
) error {
	if environmentID == uuid.Nil {
		return biz.ErrInvalidArgument
	}
	for _, report := range reports {
		if report.DeploymentID == uuid.Nil || report.RevisionID == uuid.Nil || !report.Residency.Valid() {
			return biz.ErrInvalidArgument
		}
		residency := entdeployment.ServingReportResidency(report.Residency)
		message := appdeploy.TruncateFailureMessage(report.Message)
		_, err := r.client.Deployment.Update().
			Where(
				entdeployment.ID(report.DeploymentID),
				entdeployment.EnvironmentID(environmentID),
				entdeployment.ServingRevisionID(report.RevisionID),
				// A never-reported row holds NULL in all four columns, and NULL
				// <> x is NULL rather than true, so without the IsNil arms the
				// first report for every deployment would match nothing.
				entdeployment.Or(
					entdeployment.ServingReportRevisionIDIsNil(),
					entdeployment.ServingReportRevisionIDNEQ(report.RevisionID),
					entdeployment.ServingReportResidencyIsNil(),
					entdeployment.ServingReportResidencyNEQ(residency),
					entdeployment.ServingReportFailureStageIsNil(),
					entdeployment.ServingReportFailureStageNEQ(report.FailureStage),
					entdeployment.ServingReportMessageIsNil(),
					entdeployment.ServingReportMessageNEQ(message),
				),
			).
			SetServingReportRevisionID(report.RevisionID).
			SetServingReportResidency(residency).
			SetServingReportFailureStage(report.FailureStage).
			SetServingReportMessage(message).
			SetServingReportedAt(reportedAt).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("record serving report: %w", err)
		}
	}
	return nil
}

// PoolUsageByEnvironment groups the occupancy sum by environment so a page of
// environments costs one query rather than one per row.
func (r *deploymentRepo) PoolUsageByEnvironment(
	ctx context.Context,
	environmentIDs []uuid.UUID,
) (map[uuid.UUID]biz.EnvironmentPoolUsage, error) {
	usage := make(map[uuid.UUID]biz.EnvironmentPoolUsage, len(environmentIDs))
	if len(environmentIDs) == 0 {
		return usage, nil
	}
	var rows []struct {
		EnvironmentID uuid.UUID `json:"environment_id"`
		Sum           int64     `json:"sum"`
		Count         int       `json:"count"`
	}
	err := r.client.Deployment.Query().
		Where(entdeployment.EnvironmentIDIn(environmentIDs...), occupiesPool()).
		GroupBy(entdeployment.FieldEnvironmentID).
		Aggregate(
			enterprise_ent.Sum(entdeployment.FieldIsolatedCPU),
			enterprise_ent.Count(),
		).
		Scan(ctx, &rows)
	if err != nil {
		return nil, fmt.Errorf("group deployment pool usage: %w", err)
	}
	for _, row := range rows {
		usage[row.EnvironmentID] = biz.EnvironmentPoolUsage{
			OccupiedCPU: appdeploy.MilliCPU(row.Sum),
			AppCount:    row.Count,
		}
	}
	return usage, nil
}

// ListLargestPoolShares returns the biggest occupying deployments, at most
// limit of them. The rest are accounted for by subtracting from the aggregate,
// so a pool with hundreds of apps still reads only what it shows.
func (r *deploymentRepo) ListLargestPoolShares(
	ctx context.Context,
	environmentID uuid.UUID,
	limit int,
) ([]biz.EnvironmentPoolShare, error) {
	rows, err := r.client.Deployment.Query().
		Where(entdeployment.EnvironmentID(environmentID), occupiesPool()).
		Order(enterprise_ent.Desc(entdeployment.FieldIsolatedCPU), enterprise_ent.Asc(entdeployment.FieldAppID)).
		Limit(limit).
		Select(entdeployment.FieldAppID, entdeployment.FieldIsolatedCPU).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list deployment pool shares: %w", err)
	}
	shares := make([]biz.EnvironmentPoolShare, 0, len(rows))
	for _, row := range rows {
		shares = append(shares, biz.EnvironmentPoolShare{
			AppID:       row.AppID,
			IsolatedCPU: row.IsolatedCPU,
		})
	}
	return shares, nil
}

// deploymentCPUAllocated sums everything an environment has handed out. It
// mirrors appRunnerCPUAllocated at the level above, so no caller has to know
// that a nil exclusion means "exclude nothing".
func deploymentCPUAllocated(
	ctx context.Context,
	client *enterprise_ent.Client,
	environmentID uuid.UUID,
) (appdeploy.MilliCPU, error) {
	return deploymentCPUAllocatedExcluding(ctx, client, environmentID, uuid.Nil)
}

// occupiesPool selects the deployments that are actually holding a share of
// their environment's pool: one serving a revision, or one in the middle of
// deploying. An inactive deployment stops counting the moment it stops serving,
// even though runs on its retiring revision keep executing until the
// retirement's hard stop: that drain is deliberately not charged to the pool.
//
// Undeploy releases the share immediately, which is also why a pool can be
// shrunk past apps that are no longer running.
func occupiesPool() predicate.Deployment {
	return entdeployment.Or(
		entdeployment.ServingRevisionIDNotNil(),
		entdeployment.CandidateRevisionIDNotNil(),
	)
}

// deploymentCPUAllocatedExcluding sums what an environment is currently holding,
// leaving out the deployment being changed so its own old share does not count
// against it.
//
// The database does the adding. Unlike the level above, this query takes no row
// lock — the environment row is what serialises it — so it aggregates in SQL.
// SUM over no rows is NULL in every dialect, and an environment whose only
// deployment is the excluded one is a real case, so the result is scanned as
// nullable.
func deploymentCPUAllocatedExcluding(
	ctx context.Context,
	client *enterprise_ent.Client,
	environmentID uuid.UUID,
	excludeID uuid.UUID,
) (appdeploy.MilliCPU, error) {
	query := client.Deployment.Query().
		Where(entdeployment.EnvironmentID(environmentID), occupiesPool())
	if excludeID != uuid.Nil {
		query = query.Where(entdeployment.IDNEQ(excludeID))
	}
	var totals []struct {
		Sum sql.NullInt64 `json:"sum"`
	}
	if err := query.Aggregate(enterprise_ent.Sum(entdeployment.FieldIsolatedCPU)).Scan(ctx, &totals); err != nil {
		return 0, fmt.Errorf("sum deployment cpu allocation: %w", err)
	}
	if len(totals) == 0 || !totals[0].Sum.Valid {
		return 0, nil
	}
	return appdeploy.MilliCPU(totals[0].Sum.Int64), nil
}
