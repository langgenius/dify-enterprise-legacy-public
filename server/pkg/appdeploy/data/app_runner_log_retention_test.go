package data

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
)

func TestAppRunnerLogRetentionRepo_DeletesOldestCreatedRowsByIDBoundedBatch(t *testing.T) {
	testData, _ := newTestData(t)
	client := (*ent.Client)(testData.EnterpriseClient())
	repo := NewAppRunnerLogRetentionRepo(testData.EnterpriseClient())
	cutoff := time.Date(2026, 8, 20, 15, 4, 5, 0, time.UTC)
	oldCreatedAt := cutoff.Add(-time.Hour)
	oldIDs := []uuid.UUID{
		uuid.MustParse("00000000-0000-0000-0000-000000000003"),
		uuid.MustParse("00000000-0000-0000-0000-000000000001"),
		uuid.MustParse("00000000-0000-0000-0000-000000000002"),
	}
	for _, id := range oldIDs {
		_, err := client.AppRunnerLog.Create().
			SetID(id).
			SetAppID(uuid.New()).
			SetTimestamp(cutoff.Add(time.Hour)).
			SetCreatedAt(oldCreatedAt).
			Save(t.Context())
		require.NoError(t, err)
	}
	boundaryID := uuid.MustParse("00000000-0000-0000-0000-000000000004")
	_, err := client.AppRunnerLog.Create().
		SetID(boundaryID).
		SetAppID(uuid.New()).
		SetTimestamp(cutoff.Add(-24 * time.Hour)).
		SetCreatedAt(cutoff).
		Save(t.Context())
	require.NoError(t, err)

	deleted, err := repo.DeleteExpiredBatch(t.Context(), cutoff, 2)

	require.NoError(t, err)
	require.Equal(t, 2, deleted)
	remaining, err := client.AppRunnerLog.Query().IDs(t.Context())
	require.NoError(t, err)
	require.ElementsMatch(t, []uuid.UUID{oldIDs[0], boundaryID}, remaining)
}

func TestAppRunnerLogRetentionRepo_RejectsNonPositiveBatchLimit(t *testing.T) {
	testData, _ := newTestData(t)
	repo := NewAppRunnerLogRetentionRepo(testData.EnterpriseClient())

	_, err := repo.DeleteExpiredBatch(t.Context(), time.Now(), 0)

	require.Error(t, err)
}
