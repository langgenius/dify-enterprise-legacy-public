package data

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/enterpriseaccountfilterstaging"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestShouldUseAccountFilterStagingBoundaries(t *testing.T) {
	threshold := 3
	maxCandidates := 10

	useStaging, err := ShouldUseAccountFilterStaging(common.EngineMySQL, threshold-1, threshold, maxCandidates)
	require.NoError(t, err)
	assert.False(t, useStaging)

	useStaging, err = ShouldUseAccountFilterStaging(common.EngineMySQL, threshold, threshold, maxCandidates)
	require.NoError(t, err)
	assert.False(t, useStaging)

	useStaging, err = ShouldUseAccountFilterStaging(common.EngineMySQL, threshold+1, threshold, maxCandidates)
	require.NoError(t, err)
	assert.True(t, useStaging)

	useStaging, err = ShouldUseAccountFilterStaging(common.EngineTiDB, threshold+1, threshold, maxCandidates)
	require.NoError(t, err)
	assert.True(t, useStaging)

	useStaging, err = ShouldUseAccountFilterStaging(common.EnginePostgres, threshold+1, threshold, maxCandidates)
	require.NoError(t, err)
	assert.False(t, useStaging)
}

func TestShouldUseAccountFilterStagingMaxLimit(t *testing.T) {
	_, err := ShouldUseAccountFilterStaging(common.EngineMySQL, 101, 10, 100)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrAccountFilterCandidatesTooLarge)

	stagingErr := &AccountFilterStagingError{}
	require.True(t, errors.As(err, &stagingErr))
	assert.Equal(t, "should_use", stagingErr.Op)
	assert.Equal(t, 101, stagingErr.CandidateSize)
	assert.Equal(t, 10, stagingErr.Threshold)
	assert.Equal(t, 100, stagingErr.MaxCandidates)
}

func TestExtractAccountFilterStagingFailureContext_DefaultFallback(t *testing.T) {
	defaultThreshold := 10
	defaultMax := 100

	ctx := ExtractAccountFilterStagingFailureContext(errors.New("plain error"), defaultThreshold, defaultMax)
	assert.Equal(t, "", ctx.RequestID)
	assert.Equal(t, defaultThreshold, ctx.Threshold)
	assert.Equal(t, defaultMax, ctx.MaxCandidates)
}

func TestExtractAccountFilterStagingFailureContext_FromStructuredError(t *testing.T) {
	stagingErr := &AccountFilterStagingError{
		RequestID:     "req-123",
		Threshold:     21,
		MaxCandidates: 987,
		Err:           ErrAccountFilterCandidatesTooLarge,
	}

	ctx := ExtractAccountFilterStagingFailureContext(stagingErr, 10, 100)
	assert.Equal(t, "req-123", ctx.RequestID)
	assert.Equal(t, 21, ctx.Threshold)
	assert.Equal(t, 987, ctx.MaxCandidates)
}

func TestCreateAccountFilterStagingWriteFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	client, err := NewDifyClientWithMigrateForTest(testdb.NewTestDataSource())
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*dify_ent.Client)(client).Close() })

	accountIDs := []uuid.UUID{uuid.New(), uuid.New()}
	_, err = CreateAccountFilterStaging(
		ctx,
		client,
		accountIDs,
		"unit_test_scope",
		DefaultAccountFilterStagingTTL,
	)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrAccountFilterStagingWriteFailed)

	stagingErr := &AccountFilterStagingError{}
	require.True(t, errors.As(err, &stagingErr))
	assert.Equal(t, "create_staging", stagingErr.Op)
	assert.Equal(t, len(accountIDs), stagingErr.CandidateSize)
	assert.Equal(t, "unit_test_scope", stagingErr.ScopeType)
	assert.NotEmpty(t, stagingErr.RequestID)
}

func TestCleanupExpiredAccountFilterStaging(t *testing.T) {
	ctx := context.Background()
	client, err := NewDifyClientWithMigrateForTest(testdb.NewTestDataSource())
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*dify_ent.Client)(client).Close() })

	now := time.Now().UTC()
	expiredTime := now.Add(-time.Minute)
	futureTime := now.Add(time.Minute)

	_, err = client.EnterpriseAccountFilterStaging.CreateBulk(
		client.EnterpriseAccountFilterStaging.Create().
			SetRequestID("req-1").
			SetAccountID(uuid.New()).
			SetScopeType(DefaultAccountFilterScope).
			SetExpiredAt(expiredTime),
		client.EnterpriseAccountFilterStaging.Create().
			SetRequestID("req-1").
			SetAccountID(uuid.New()).
			SetScopeType(DefaultAccountFilterScope).
			SetExpiredAt(expiredTime),
		client.EnterpriseAccountFilterStaging.Create().
			SetRequestID("req-2").
			SetAccountID(uuid.New()).
			SetScopeType(DefaultAccountFilterScope).
			SetExpiredAt(futureTime),
	).Save(ctx)
	require.NoError(t, err)

	deleted, err := CleanupExpiredAccountFilterStaging(ctx, client, now, 1, 1)
	require.NoError(t, err)
	assert.Equal(t, 1, deleted)

	remainingExpired, err := client.EnterpriseAccountFilterStaging.Query().
		Where(enterpriseaccountfilterstaging.ExpiredAtLT(now)).
		Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, remainingExpired)

	deleted, err = CleanupExpiredAccountFilterStaging(ctx, client, now, 10, 10)
	require.NoError(t, err)
	assert.Equal(t, 1, deleted)

	total, err := client.EnterpriseAccountFilterStaging.Query().Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, total)
}
