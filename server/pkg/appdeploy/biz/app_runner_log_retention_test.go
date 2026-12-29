package biz

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type appRunnerLogRetentionRepoStub struct {
	deleted []int
	cutoffs []time.Time
	limits  []int
	err     error
}

func (r *appRunnerLogRetentionRepoStub) DeleteExpiredBatch(
	_ context.Context,
	cutoff time.Time,
	limit int,
) (int, error) {
	r.cutoffs = append(r.cutoffs, cutoff)
	r.limits = append(r.limits, limit)
	if r.err != nil {
		return 0, r.err
	}
	deleted := r.deleted[0]
	r.deleted = r.deleted[1:]
	return deleted, nil
}

func TestAppRunnerLogRetentionUsecase_DeletesBatchesUntilEmpty(t *testing.T) {
	repo := &appRunnerLogRetentionRepoStub{deleted: []int{500, 3, 0}}
	retention, err := NewAppRunnerLogRetention(30)
	require.NoError(t, err)
	usecase := NewAppRunnerLogRetentionUsecase(repo, retention)
	now := time.Date(2026, 8, 20, 15, 4, 5, 0, time.FixedZone("UTC+8", 8*60*60))

	deleted, err := usecase.PurgeExpired(t.Context(), now)

	require.NoError(t, err)
	require.Equal(t, 503, deleted)
	require.Equal(t, []int{500, 500, 500}, repo.limits)
	wantCutoff := now.UTC().AddDate(0, 0, -30)
	require.Equal(t, []time.Time{wantCutoff, wantCutoff, wantCutoff}, repo.cutoffs)
}

func TestAppRunnerLogRetentionUsecase_StopsAfterBatchFailure(t *testing.T) {
	wantErr := errors.New("database unavailable")
	repo := &appRunnerLogRetentionRepoStub{err: wantErr}
	retention, err := NewAppRunnerLogRetention(30)
	require.NoError(t, err)
	usecase := NewAppRunnerLogRetentionUsecase(repo, retention)

	deleted, err := usecase.PurgeExpired(t.Context(), time.Now())

	require.Zero(t, deleted)
	require.ErrorIs(t, err, wantErr)
	require.Len(t, repo.cutoffs, 1)
}
