package biz

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/data"
)

type retirementReaperRepo struct {
	RevisionRetirementRepo
	RevisionRetirementTxRepo
	calls              *[]string
	now                time.Time
	limit              int
	pruned             int
	prunedEnvironments []uuid.UUID
	purged             int
	pruneErr           error
	purgeErr           error
	transaction        *retirementReaperTransaction
	modes              map[uuid.UUID]appdeploy.EnvironmentMode
}

type retirementReaperDeploymentRepo struct {
	DeploymentRepo
	DeploymentTxRepo
	calls    *[]string
	limit    int
	purged   int
	purgeErr error
}

type retirementReaperTransaction struct {
	calls     *[]string
	commits   int
	rollbacks int
}

func (tx *retirementReaperTransaction) Commit() error {
	tx.commits++
	*tx.calls = append(*tx.calls, "commit")
	return nil
}

func (tx *retirementReaperTransaction) Rollback() error {
	tx.rollbacks++
	*tx.calls = append(*tx.calls, "rollback")
	return nil
}

func (r retirementReaperRepo) Begin(context.Context) (data.TransactionalRepository[RevisionRetirementTxRepo], error) {
	return r, nil
}

func (r retirementReaperRepo) GetTx() data.Transaction { return r.transaction }

func (r retirementReaperRepo) Unwrap() RevisionRetirementTxRepo { return r }

func (r retirementReaperRepo) PruneDue(_ context.Context, now time.Time, limit int) (RetirementPruneResult, error) {
	*r.calls = append(*r.calls, "prune retirements")
	if !now.Equal(r.now) || limit != r.limit {
		return RetirementPruneResult{}, ErrInvalidArgument
	}
	return RetirementPruneResult{Count: r.pruned, EnvironmentIDs: r.prunedEnvironments}, r.pruneErr
}

func (r retirementReaperDeploymentRepo) AttachTx(data.Transaction) (data.AttachableTransactionalRepository[DeploymentTxRepo], error) {
	return r, nil
}

func (r retirementReaperDeploymentRepo) GetTx() data.Transaction { return nil }

func (r retirementReaperDeploymentRepo) Unwrap() DeploymentTxRepo { return r }

func (r retirementReaperDeploymentRepo) PurgeInactive(_ context.Context, limit int) (int, error) {
	*r.calls = append(*r.calls, "purge deployments")
	if limit != r.limit {
		return 0, ErrInvalidArgument
	}
	return r.purged, r.purgeErr
}

type reaperEnvironmentRepo struct {
	EnvironmentRepo
	modes map[uuid.UUID]appdeploy.EnvironmentMode
}

func (r reaperEnvironmentRepo) Get(_ context.Context, id uuid.UUID) (*Environment, error) {
	mode, ok := r.modes[id]
	if !ok {
		return nil, ErrEnvironmentNotFound
	}
	return &Environment{ID: id, Mode: mode}, nil
}

type reaperConvergeRequester struct {
	calls     *[]string
	requested []uuid.UUID
}

func (r *reaperConvergeRequester) RequestEnvironmentConverge(environmentID uuid.UUID) {
	*r.calls = append(*r.calls, "converge")
	r.requested = append(r.requested, environmentID)
}

func newRetirementReaperFixture(repo retirementReaperRepo) (*RetirementReaper, *reaperConvergeRequester) {
	repo.transaction.calls = repo.calls
	converge := &reaperConvergeRequester{calls: repo.calls}
	reaper := NewRetirementReaper(repo, retirementReaperDeploymentRepo{
		calls:    repo.calls,
		limit:    repo.limit,
		purged:   repo.purged,
		purgeErr: repo.purgeErr,
	}, reaperEnvironmentRepo{modes: repo.modes}, converge, discardLogger())
	return reaper, converge
}

func TestRetirementReaperPrunesBeforePurgingDeployments(t *testing.T) {
	now := time.Date(2026, time.August, 2, 10, 0, 0, 0, time.UTC)
	const limit = 100
	calls := make([]string, 0, 3)
	transaction := &retirementReaperTransaction{}
	reaper, converge := newRetirementReaperFixture(retirementReaperRepo{
		calls:       &calls,
		now:         now,
		limit:       limit,
		pruned:      3,
		purged:      4,
		transaction: transaction,
	})

	result, err := reaper.Run(t.Context(), now, limit)

	require.NoError(t, err)
	require.Equal(t, RetirementReapResult{Pruned: 3, PurgedDeployments: 4}, result)
	require.Equal(t, []string{"prune retirements", "purge deployments", "commit"}, calls)
	require.Equal(t, 1, transaction.commits)
	require.Zero(t, transaction.rollbacks)
	require.Empty(t, converge.requested)
}

func TestRetirementReaperConvergesPrunedIsolatedEnvironmentsAfterCommit(t *testing.T) {
	now := time.Date(2026, time.August, 2, 10, 0, 0, 0, time.UTC)
	const limit = 100
	isolated, shared, missing := uuid.New(), uuid.New(), uuid.New()
	calls := make([]string, 0, 4)
	reaper, converge := newRetirementReaperFixture(retirementReaperRepo{
		calls:              &calls,
		now:                now,
		limit:              limit,
		pruned:             3,
		prunedEnvironments: []uuid.UUID{isolated, shared, missing},
		modes: map[uuid.UUID]appdeploy.EnvironmentMode{
			isolated: appdeploy.EnvironmentModeIsolated,
			shared:   appdeploy.EnvironmentModeShared,
		},
		transaction: &retirementReaperTransaction{},
	})

	result, err := reaper.Run(t.Context(), now, limit)

	require.NoError(t, err)
	require.Equal(t, 3, result.Pruned)
	require.Equal(t, []string{"prune retirements", "purge deployments", "commit", "converge"}, calls)
	require.Equal(t, []uuid.UUID{isolated}, converge.requested)
}

func TestRetirementReaperRollsBackAFailedDeploymentPurge(t *testing.T) {
	now := time.Date(2026, time.August, 2, 10, 0, 0, 0, time.UTC)
	const limit = 100
	isolated := uuid.New()
	purgeErr := errors.New("purge deployments")
	calls := make([]string, 0, 3)
	transaction := &retirementReaperTransaction{}
	reaper, converge := newRetirementReaperFixture(retirementReaperRepo{
		calls:              &calls,
		now:                now,
		limit:              limit,
		pruned:             3,
		prunedEnvironments: []uuid.UUID{isolated},
		modes:              map[uuid.UUID]appdeploy.EnvironmentMode{isolated: appdeploy.EnvironmentModeIsolated},
		purgeErr:           purgeErr,
		transaction:        transaction,
	})

	result, err := reaper.Run(t.Context(), now, limit)

	require.ErrorIs(t, err, purgeErr)
	require.Zero(t, result)
	require.Equal(t, []string{"prune retirements", "purge deployments", "rollback"}, calls)
	require.Zero(t, transaction.commits)
	require.Equal(t, 1, transaction.rollbacks)
	require.Empty(t, converge.requested)
}

func TestRetirementReaperRollsBackAFailedPrune(t *testing.T) {
	now := time.Date(2026, time.August, 2, 10, 0, 0, 0, time.UTC)
	const limit = 100
	pruneErr := errors.New("prune retirements")
	calls := make([]string, 0, 2)
	transaction := &retirementReaperTransaction{}
	reaper, _ := newRetirementReaperFixture(retirementReaperRepo{
		calls:       &calls,
		now:         now,
		limit:       limit,
		pruneErr:    pruneErr,
		transaction: transaction,
	})

	result, err := reaper.Run(t.Context(), now, limit)

	require.ErrorIs(t, err, pruneErr)
	require.Zero(t, result)
	require.Equal(t, []string{"prune retirements", "rollback"}, calls)
	require.Zero(t, transaction.commits)
	require.Equal(t, 1, transaction.rollbacks)
}
