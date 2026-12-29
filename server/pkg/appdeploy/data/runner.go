package data

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entdeployment "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deployment"
	entenvironment "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environment"
	entrunner "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/runner"
)

var _ basedata.AttachableTransactionalRepository[biz.RunnerTxRepo] = (*runnerRepo)(nil)

type runnerRepo struct {
	client      *enterprise_ent.Client
	transaction basedata.Transaction
}

func NewRunnerRepo(enterpriseClient basedata.EnterpriseClient) biz.RunnerRepo {
	return &runnerRepo{client: (*enterprise_ent.Client)(enterpriseClient)}
}

func (r *runnerRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.RunnerTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("start app-runner transaction: %w", err)
	}
	return &runnerRepo{client: tx.Client(), transaction: tx}, nil
}

func (r *runnerRepo) GetTx() basedata.Transaction {
	return r.transaction
}

func (r *runnerRepo) Unwrap() biz.RunnerTxRepo {
	return r
}

func (r *runnerRepo) AttachTx(tx basedata.Transaction) (basedata.AttachableTransactionalRepository[biz.RunnerTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	return basedata.AttachEntTx(tx, func(entTx *enterprise_ent.Tx) biz.RunnerTxRepo {
		return &runnerRepo{client: entTx.Client(), transaction: entTx}
	})
}

func (r *runnerRepo) GetOrCreate(ctx context.Context, cmd biz.CreateRunnerCmd) (*biz.Runner, error) {
	if err := r.lockOwnerEnvironment(ctx, cmd); err != nil {
		return nil, err
	}
	row, err := r.queryByOwner(ctx, cmd.OwnerType, cmd.OwnerID)
	if err == nil {
		if row.EnvironmentID != cmd.EnvironmentID || (cmd.ID != uuid.Nil && row.ID != cmd.ID) {
			return nil, biz.ErrRunnerConflict
		}
		return toRunner(row), nil
	}
	if !basedata.IsNotFound(err) {
		return nil, fmt.Errorf("query app-runner by owner: %w", err)
	}

	runnerID := cmd.ID
	if runnerID == uuid.Nil {
		runnerID = uuid.New()
	}
	row, err = r.client.Runner.Create().
		SetID(runnerID).
		SetOwnerType(toEntRunnerOwnerType(cmd.OwnerType)).
		SetOwnerID(cmd.OwnerID).
		SetEnvironmentID(cmd.EnvironmentID).
		SetEndpoint(strings.TrimSpace(cmd.Endpoint)).
		SetJoinTokenDigest(strings.TrimSpace(cmd.JoinTokenDigest)).
		Save(ctx)
	if err != nil {
		if enterprise_ent.IsConstraintError(err) {
			row, queryErr := r.queryByOwner(ctx, cmd.OwnerType, cmd.OwnerID)
			if queryErr != nil {
				return nil, fmt.Errorf("query app-runner after create conflict: %w", queryErr)
			}
			if row.EnvironmentID != cmd.EnvironmentID || (cmd.ID != uuid.Nil && row.ID != cmd.ID) {
				return nil, biz.ErrRunnerConflict
			}
			return toRunner(row), nil
		}
		return nil, fmt.Errorf("create app-runner: %w", err)
	}
	return toRunner(row), nil
}

func (r *runnerRepo) lockOwnerEnvironment(ctx context.Context, cmd biz.CreateRunnerCmd) error {
	environment, err := r.client.Environment.Query().
		Where(
			entenvironment.ID(cmd.EnvironmentID),
			func(selector *entsql.Selector) { lockSelector(selector) },
		).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrEnvironmentNotFound
		}
		return fmt.Errorf("check app-runner environment: %w", err)
	}
	if environment.Status == appdeploy.EnvironmentStatusDeleting {
		return biz.ErrEnvironmentNotReady
	}
	switch cmd.OwnerType {
	case biz.RunnerOwnerTypeEnvironment:
		if cmd.OwnerID != cmd.EnvironmentID {
			return biz.ErrRunnerConflict
		}
		if environment.Backend == appdeploy.EnvironmentBackendExternal &&
			(environment.Mode != appdeploy.EnvironmentModeShared ||
				(environment.Status != appdeploy.EnvironmentStatusPending &&
					environment.Status != appdeploy.EnvironmentStatusReady) ||
				strings.TrimSpace(cmd.Endpoint) == "") {
			return biz.ErrRunnerRegistrationNotAllowed
		}
	case biz.RunnerOwnerTypeDeployment:
		if environment.Backend != appdeploy.EnvironmentBackendKubernetes ||
			environment.Mode != appdeploy.EnvironmentModeIsolated ||
			environment.Status != appdeploy.EnvironmentStatusReady {
			return biz.ErrRunnerConflict
		}
		matches, err := r.client.Deployment.Query().
			Where(
				entdeployment.ID(cmd.OwnerID),
				entdeployment.EnvironmentID(cmd.EnvironmentID),
			).
			Exist(ctx)
		if err != nil {
			return fmt.Errorf("check app-runner deployment: %w", err)
		}
		if !matches {
			return biz.ErrRunnerConflict
		}
	}
	return nil
}

func (r *runnerRepo) Get(ctx context.Context, id uuid.UUID) (*biz.Runner, error) {
	row, err := r.client.Runner.Get(ctx, id)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrRunnerNotFound
		}
		return nil, fmt.Errorf("get app-runner: %w", err)
	}
	return toRunner(row), nil
}

func (r *runnerRepo) GetByOwner(ctx context.Context, ownerType biz.RunnerOwnerType, ownerID uuid.UUID) (*biz.Runner, error) {
	if !ownerType.Valid() || ownerID == uuid.Nil {
		return nil, biz.ErrInvalidArgument
	}
	row, err := r.queryByOwner(ctx, ownerType, ownerID)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrRunnerNotFound
		}
		return nil, fmt.Errorf("get app-runner by owner: %w", err)
	}
	return toRunner(row), nil
}

func (r *runnerRepo) ListByOwners(
	ctx context.Context,
	ownerType biz.RunnerOwnerType,
	ownerIDs []uuid.UUID,
) ([]*biz.Runner, error) {
	if !ownerType.Valid() {
		return nil, biz.ErrInvalidArgument
	}
	if len(ownerIDs) == 0 {
		return nil, nil
	}
	rows, err := r.client.Runner.Query().
		Where(
			entrunner.OwnerTypeEQ(toEntRunnerOwnerType(ownerType)),
			entrunner.OwnerIDIn(ownerIDs...),
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list app-runners by owner: %w", err)
	}
	runners := make([]*biz.Runner, 0, len(rows))
	for _, row := range rows {
		runners = append(runners, toRunner(row))
	}
	return runners, nil
}

func (r *runnerRepo) queryByOwner(ctx context.Context, ownerType biz.RunnerOwnerType, ownerID uuid.UUID) (*enterprise_ent.Runner, error) {
	return r.client.Runner.Query().
		Where(
			entrunner.OwnerTypeEQ(toEntRunnerOwnerType(ownerType)),
			entrunner.OwnerID(ownerID),
		).
		Only(ctx)
}

func (r *runnerRepo) TouchConnection(ctx context.Context, id uuid.UUID, connectedAt time.Time) error {
	n, err := r.client.Runner.Update().
		Where(entrunner.ID(id)).
		SetLastConnectedAt(connectedAt).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("touch app-runner connection: %w", err)
	}
	if n == 0 {
		return biz.ErrRunnerNotFound
	}
	return nil
}

// RecordReconcile reads the stored revision before writing because the
// regression it has to spot is a comparison against that stored value, and no
// portable single statement expresses one. A runner reconciles serially, so the
// only writer of its row is the call this one is racing with itself.
func (r *runnerRepo) RecordReconcile(ctx context.Context, observation biz.RunnerObservation) error {
	row, err := r.client.Runner.Get(ctx, observation.RunnerID)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrRunnerNotFound
		}
		return fmt.Errorf("get app-runner for reconcile observation: %w", err)
	}
	update := r.client.Runner.UpdateOneID(observation.RunnerID).
		SetLastConnectedAt(observation.ReconciledAt).
		SetAppliedAssignmentRevision(observation.AppliedAssignmentRevision)
	switch {
	case observation.AppliedAssignmentRevision < row.AppliedAssignmentRevision:
		update.SetAppliedRegressedAt(observation.ReconciledAt)
	case observation.AppliedAssignmentRevision > row.AppliedAssignmentRevision:
		update.ClearAppliedRegressedAt()
	}
	if err := update.Exec(ctx); err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrRunnerNotFound
		}
		return fmt.Errorf("record app-runner reconcile observation: %w", err)
	}
	return nil
}

func (r *runnerRepo) InitializeJoinTokenDigest(ctx context.Context, id uuid.UUID, digest string) error {
	if id == uuid.Nil {
		return biz.ErrInvalidArgument
	}
	if err := validateRunnerJoinTokenDigest(digest); err != nil {
		return err
	}
	n, err := r.client.Runner.Update().
		Where(
			entrunner.ID(id),
			entrunner.JoinTokenDigestEQ(""),
		).
		SetJoinTokenDigest(strings.TrimSpace(digest)).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("initialize app-runner join token digest: %w", err)
	}
	if n == 0 {
		return biz.ErrRunnerConflict
	}
	return nil
}

func (r *runnerRepo) RotateJoinTokenDigest(ctx context.Context, id uuid.UUID, digest string) error {
	if id == uuid.Nil {
		return biz.ErrInvalidArgument
	}
	if err := validateRunnerJoinTokenDigest(digest); err != nil {
		return err
	}
	n, err := r.client.Runner.Update().
		Where(entrunner.ID(id)).
		SetJoinTokenDigest(strings.TrimSpace(digest)).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("rotate app-runner join token digest: %w", err)
	}
	if n == 0 {
		return biz.ErrRunnerNotFound
	}
	return nil
}

func toEntRunnerOwnerType(ownerType biz.RunnerOwnerType) entrunner.OwnerType {
	return entrunner.OwnerType(ownerType)
}

func toRunner(row *enterprise_ent.Runner) *biz.Runner {
	return &biz.Runner{
		ID:                        row.ID,
		OwnerType:                 biz.RunnerOwnerType(row.OwnerType),
		OwnerID:                   row.OwnerID,
		EnvironmentID:             row.EnvironmentID,
		Endpoint:                  row.Endpoint,
		JoinTokenDigest:           row.JoinTokenDigest,
		LastConnectedAt:           cloneTime(row.LastConnectedAt),
		AppliedAssignmentRevision: row.AppliedAssignmentRevision,
		AppliedRegressedAt:        cloneTime(row.AppliedRegressedAt),
		CreatedAt:                 row.CreatedAt,
		UpdatedAt:                 row.UpdatedAt,
	}
}

func validateRunnerJoinTokenDigest(digest string) error {
	const prefix = "sha256:"
	digest = strings.TrimSpace(digest)
	if !strings.HasPrefix(digest, prefix) {
		return biz.ErrInvalidArgument
	}
	sum, err := hex.DecodeString(strings.TrimPrefix(digest, prefix))
	if err != nil || len(sum) != 32 {
		return biz.ErrInvalidArgument
	}
	return nil
}
