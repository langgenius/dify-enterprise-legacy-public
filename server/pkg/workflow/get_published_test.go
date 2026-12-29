package workflow_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

// newWorkflowTestClient builds a dify test client whose `workflows` table is
// created explicitly: the Workflow ent schema is annotated Skip:true (Dify owns
// the table), so ent's migrator does not create it.
func newWorkflowTestClient(t *testing.T) data.DifyClient {
	t.Helper()
	ds := testdb.NewUniqueTestDataSource()
	source, err := ds.GetSource()
	require.NoError(t, err)

	db, err := sql.Open("sqlite3", source)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS workflows (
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

	client, err := data.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	return client
}

type seedWorkflow struct {
	id            uuid.UUID
	tenantID      uuid.UUID
	appID         uuid.UUID
	appType       string
	version       string
	markedName    string
	markedComment string
	envVars       string
	createdBy     uuid.UUID
}

func seedWorkflowRow(t *testing.T, client data.DifyClient, w seedWorkflow) {
	t.Helper()
	now := time.Now().UTC()
	appType := w.appType
	if appType == "" {
		appType = workflow.TypeWorkflow
	}
	createdBy := w.createdBy
	if createdBy == uuid.Nil {
		createdBy = uuid.New()
	}
	_, err := (*dify_ent.Client)(client).Workflow.Create().
		SetID(w.id).
		SetTenantID(w.tenantID).
		SetAppID(w.appID).
		SetType(appType).
		SetVersion(w.version).
		SetGraph("{}").
		SetMarkedName(w.markedName).
		SetMarkedComment(w.markedComment).
		SetEnvironmentVariables(w.envVars).
		SetCreatedBy(createdBy).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		Save(context.Background())
	require.NoError(t, err)
}

func seedAccount(t *testing.T, client data.DifyClient, id uuid.UUID, name string) {
	t.Helper()
	now := time.Now().UTC()
	_, err := (*dify_ent.Client)(client).DifyAccount.Create().
		SetID(id).
		SetEmail(name + "@example.com").
		SetName(name).
		SetPassword("").
		SetPasswordSalt("").
		SetInterfaceLanguage("en-US").
		SetInterfaceTheme("light").
		SetTimezone("UTC").
		SetInitializedAt(now).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		SetLastActiveAt(now).
		Save(context.Background())
	require.NoError(t, err)
}

func newWorkflowUsecase(t *testing.T, client data.DifyClient) workflow.WorkflowUsecase {
	t.Helper()
	return workflow.NewWorkflowUsecase(client, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestGetPublished_ReturnsPublishedWorkflow(t *testing.T) {
	client := newWorkflowTestClient(t)
	uc := newWorkflowUsecase(t, client)

	tenantID, appID, workflowID := uuid.New(), uuid.New(), uuid.New()
	seedWorkflowRow(t, client, seedWorkflow{
		id: workflowID, tenantID: tenantID, appID: appID,
		version: "2026-07-10", markedName: "v1", markedComment: "first cut", envVars: `{"a":"b"}`,
	})

	got, err := uc.GetPublished(context.Background(), tenantID, appID, workflowID)
	require.NoError(t, err)
	assert.Equal(t, workflowID.String(), got.ID)
	assert.Equal(t, "2026-07-10", got.Version)
	assert.Equal(t, "v1", got.MarkedName)
	assert.Equal(t, "first cut", got.MarkedComment)
	assert.Equal(t, `{"a":"b"}`, got.EnvironmentVariables)
}

func TestGetPublished_RejectsDraft(t *testing.T) {
	client := newWorkflowTestClient(t)
	uc := newWorkflowUsecase(t, client)

	tenantID, appID, workflowID := uuid.New(), uuid.New(), uuid.New()
	seedWorkflowRow(t, client, seedWorkflow{id: workflowID, tenantID: tenantID, appID: appID, version: "draft"})

	_, err := uc.GetPublished(context.Background(), tenantID, appID, workflowID)
	require.Error(t, err)
	assert.True(t, errors.Is(err, workflow.ErrWorkflowVersionNotPublished))
}

func TestGetPublished_NotFoundForMissingRow(t *testing.T) {
	client := newWorkflowTestClient(t)
	uc := newWorkflowUsecase(t, client)

	_, err := uc.GetPublished(context.Background(), uuid.New(), uuid.New(), uuid.New())
	require.Error(t, err)
	assert.True(t, errors.Is(err, workflow.ErrWorkflowNotFound))
}

func TestGetPublished_ScopedByTenantAndApp(t *testing.T) {
	client := newWorkflowTestClient(t)
	uc := newWorkflowUsecase(t, client)

	tenantID, appID, workflowID := uuid.New(), uuid.New(), uuid.New()
	seedWorkflowRow(t, client, seedWorkflow{id: workflowID, tenantID: tenantID, appID: appID, version: "2026-07-10"})

	_, err := uc.GetPublished(context.Background(), uuid.New(), appID, workflowID)
	assert.True(t, errors.Is(err, workflow.ErrWorkflowNotFound), "cross-tenant lookup must miss")

	_, err = uc.GetPublished(context.Background(), tenantID, uuid.New(), workflowID)
	assert.True(t, errors.Is(err, workflow.ErrWorkflowNotFound), "cross-app lookup must miss")
}

func TestListPublishedByIDs_ReturnsPublishedWorkflowsInScope(t *testing.T) {
	client := newWorkflowTestClient(t)
	uc := newWorkflowUsecase(t, client)

	tenantID, appID := uuid.New(), uuid.New()
	workflowID, chatflowID := uuid.New(), uuid.New()
	draftID, otherTenantWorkflowID, otherAppWorkflowID := uuid.New(), uuid.New(), uuid.New()
	seedWorkflowRow(t, client, seedWorkflow{id: workflowID, tenantID: tenantID, appID: appID, appType: workflow.TypeWorkflow, version: "v1"})
	seedWorkflowRow(t, client, seedWorkflow{id: chatflowID, tenantID: tenantID, appID: appID, appType: workflow.TypeChat, version: "v2"})
	seedWorkflowRow(t, client, seedWorkflow{id: draftID, tenantID: tenantID, appID: appID, version: "draft"})
	seedWorkflowRow(t, client, seedWorkflow{id: otherTenantWorkflowID, tenantID: uuid.New(), appID: appID, version: "v3"})
	seedWorkflowRow(t, client, seedWorkflow{id: otherAppWorkflowID, tenantID: tenantID, appID: uuid.New(), version: "v4"})

	got, err := uc.ListPublishedByIDs(t.Context(), tenantID, appID, []uuid.UUID{
		workflowID,
		chatflowID,
		draftID,
		otherTenantWorkflowID,
		otherAppWorkflowID,
		uuid.New(),
	})
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.ElementsMatch(t, []string{workflowID.String(), chatflowID.String()}, []string{got[0].ID, got[1].ID})
	types := map[string]string{got[0].ID: got[0].AppType, got[1].ID: got[1].AppType}
	require.Equal(t, workflow.TypeWorkflow, types[workflowID.String()])
	require.Equal(t, workflow.TypeChat, types[chatflowID.String()])
}

func TestListPublishedByIDs_EmptyIDsReturnsEmpty(t *testing.T) {
	uc := newWorkflowUsecase(t, newWorkflowTestClient(t))

	got, err := uc.ListPublishedByIDs(t.Context(), uuid.New(), uuid.New(), nil)
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestListPublishedByApp_ReturnsOnlyPublishedWorkflowsInScope(t *testing.T) {
	client := newWorkflowTestClient(t)
	uc := newWorkflowUsecase(t, client)

	tenantID, appID := uuid.New(), uuid.New()
	workflowID, chatflowID := uuid.New(), uuid.New()
	seedWorkflowRow(t, client, seedWorkflow{id: workflowID, tenantID: tenantID, appID: appID, appType: workflow.TypeWorkflow, version: "v1"})
	seedWorkflowRow(t, client, seedWorkflow{id: chatflowID, tenantID: tenantID, appID: appID, appType: workflow.TypeChat, version: "v2"})
	seedWorkflowRow(t, client, seedWorkflow{id: uuid.New(), tenantID: tenantID, appID: appID, version: "draft"})
	seedWorkflowRow(t, client, seedWorkflow{id: uuid.New(), tenantID: uuid.New(), appID: appID, version: "v3"})
	seedWorkflowRow(t, client, seedWorkflow{id: uuid.New(), tenantID: tenantID, appID: uuid.New(), version: "v4"})

	got, err := uc.ListPublishedByApp(t.Context(), tenantID, appID)
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.ElementsMatch(t, []string{workflowID.String(), chatflowID.String()}, []string{got[0].ID, got[1].ID})
	types := map[string]string{got[0].ID: got[0].AppType, got[1].ID: got[1].AppType}
	require.Equal(t, workflow.TypeWorkflow, types[workflowID.String()])
	require.Equal(t, workflow.TypeChat, types[chatflowID.String()])
}

func TestListByApp_ReturnsAllVersionsInDescendingOrder(t *testing.T) {
	client := newWorkflowTestClient(t)
	uc := newWorkflowUsecase(t, client)

	tenantID, appID := uuid.New(), uuid.New()
	oldID, draftID, latestID := uuid.New(), uuid.New(), uuid.New()
	seedWorkflowRow(t, client, seedWorkflow{
		id: oldID, tenantID: tenantID, appID: appID,
		version: "2026-07-01 00:00:00", markedName: "old", markedComment: "old comment",
	})
	seedWorkflowRow(t, client, seedWorkflow{
		id: draftID, tenantID: tenantID, appID: appID,
		version: "draft", markedName: "draft", markedComment: "draft comment",
	})
	seedWorkflowRow(t, client, seedWorkflow{
		id: latestID, tenantID: tenantID, appID: appID,
		version: "2026-07-02 00:00:00", markedName: "latest", markedComment: "latest comment",
	})
	seedWorkflowRow(t, client, seedWorkflow{
		id: uuid.New(), tenantID: uuid.New(), appID: appID,
		version: "2026-07-03 00:00:00",
	})
	seedWorkflowRow(t, client, seedWorkflow{
		id: uuid.New(), tenantID: tenantID, appID: uuid.New(),
		version: "2026-07-03 00:00:00",
	})

	got, err := uc.ListByApp(t.Context(), tenantID, appID)
	require.NoError(t, err)
	require.Len(t, got, 3)
	assert.Equal(t, []string{draftID.String(), latestID.String(), oldID.String()}, []string{got[0].ID, got[1].ID, got[2].ID})
	assert.Equal(t, "draft", got[0].Version)
	assert.Equal(t, "draft", got[0].MarkedName)
	assert.Equal(t, "draft comment", got[0].MarkedComment)
	assert.Equal(t, "2026-07-02 00:00:00", got[1].Version)
	assert.Equal(t, "latest", got[1].MarkedName)
	assert.Equal(t, "latest comment", got[1].MarkedComment)
}

func TestListByApp_ResolvesAuthorNames(t *testing.T) {
	client := newWorkflowTestClient(t)
	uc := newWorkflowUsecase(t, client)

	tenantID, appID := uuid.New(), uuid.New()
	authorID, deletedAuthorID := uuid.New(), uuid.New()
	seedAccount(t, client, authorID, "Ming")
	seedWorkflowRow(t, client, seedWorkflow{
		id: uuid.New(), tenantID: tenantID, appID: appID,
		version: "2026-07-02 00:00:00", createdBy: authorID,
	})
	seedWorkflowRow(t, client, seedWorkflow{
		id: uuid.New(), tenantID: tenantID, appID: appID,
		version: "2026-07-01 00:00:00", createdBy: deletedAuthorID,
	})

	got, err := uc.ListByApp(t.Context(), tenantID, appID)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, authorID.String(), got[0].CreatedByID)
	assert.Equal(t, "Ming", got[0].CreatedByName)
	assert.Equal(t, "Ming@example.com", got[0].CreatedByEmail)
	assert.False(t, got[0].CreatedAt.IsZero())
	assert.Equal(t, deletedAuthorID.String(), got[1].CreatedByID)
	assert.Empty(t, got[1].CreatedByName, "a removed account leaves only the id")
	assert.Empty(t, got[1].CreatedByEmail)
}
