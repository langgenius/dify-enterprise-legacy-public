package data

import (
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
)

func createDifyWorkflowTable(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`CREATE TABLE workflows (
		id text PRIMARY KEY,
		tenant_id text NOT NULL,
		app_id text NOT NULL,
		type text NOT NULL,
		version text NOT NULL,
		version_number integer,
		graph text,
		marked_name text DEFAULT '',
		marked_comment text DEFAULT '',
		environment_variables text DEFAULT '{}',
		created_by text,
		created_at datetime,
		updated_by text,
		updated_at datetime
	)`)
	require.NoError(t, err)
}

func seedDifyWorkflowVersion(
	t *testing.T,
	client *difyent.Client,
	id, tenantID, appID uuid.UUID,
	version string,
) {
	t.Helper()
	moment := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, client.Workflow.Create().
		SetID(id).
		SetTenantID(tenantID).
		SetAppID(appID).
		SetType("workflow").
		SetVersion(version).
		SetGraph("{}").
		SetCreatedBy(uuid.New()).
		SetCreatedAt(moment).
		SetUpdatedAt(moment).
		Exec(t.Context()))
}

func TestSourceVersionBacklogRepo_CountsOnlyNewerPublishedVersionsOfTheSameApp(t *testing.T) {
	testData, _ := newTestData(t)
	createDifyWorkflowTable(t, testData.sqlDB)
	client := (*difyent.Client)(testData.dify)
	tenantID, appID, otherAppID := uuid.New(), uuid.New(), uuid.New()
	servedID, latestID := uuid.New(), uuid.New()

	seedDifyWorkflowVersion(t, client, uuid.New(), tenantID, appID, "2026-04-01 00:00:00")
	seedDifyWorkflowVersion(t, client, servedID, tenantID, appID, "2026-05-01 00:00:00")
	seedDifyWorkflowVersion(t, client, uuid.New(), tenantID, appID, "2026-06-01 00:00:00")
	seedDifyWorkflowVersion(t, client, latestID, tenantID, appID, "2026-07-01 00:00:00")
	seedDifyWorkflowVersion(t, client, uuid.New(), tenantID, appID, draftWorkflowVersion)
	seedDifyWorkflowVersion(t, client, uuid.New(), tenantID, otherAppID, "2026-08-01 00:00:00")

	behind, err := NewSourceVersionBacklogRepo(testData.dify).
		CountNewerPublished(t.Context(), []uuid.UUID{servedID, latestID, uuid.New()})

	require.NoError(t, err)
	require.Equal(t, int32(2), behind[servedID],
		"the draft and another app's version must not count")
	require.Equal(t, int32(0), behind[latestID])
	require.Len(t, behind, 2, "a version Dify no longer has stays absent")
}
