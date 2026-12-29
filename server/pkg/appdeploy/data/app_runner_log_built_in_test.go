package data

import (
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

type builtInInteractionFixture struct {
	repo   biz.BuiltInAppRunnerLogRepo
	client *difyent.Client
	db     *sql.DB
}

func newBuiltInInteractionFixture(t *testing.T) *builtInInteractionFixture {
	t.Helper()
	ds := testdb.NewUniqueTestDataSource()
	source, err := ds.GetSource()
	require.NoError(t, err)
	db, err := sql.Open("sqlite3", source)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	createBuiltInInteractionTables(t, db)
	client, err := basedata.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, (*difyent.Client)(client).Close()) })
	return &builtInInteractionFixture{
		repo:   NewBuiltInAppRunnerLogRepo(client),
		client: (*difyent.Client)(client),
		db:     db,
	}
}

func createBuiltInInteractionTables(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, statement := range []string{
		`CREATE TABLE apps (
			id text PRIMARY KEY,
			tenant_id text NOT NULL,
			name text NOT NULL,
			mode text NOT NULL
		)`,
		`CREATE TABLE workflow_runs (
			id text PRIMARY KEY,
			tenant_id text NOT NULL,
			app_id text NOT NULL,
			workflow_id text NOT NULL,
			type text NOT NULL,
			triggered_from text NOT NULL,
			status text NOT NULL,
			error text,
			elapsed_time real NOT NULL DEFAULT 0,
			total_tokens integer NOT NULL DEFAULT 0,
			total_steps integer DEFAULT 0,
			created_by_role text NOT NULL,
			created_by text NOT NULL,
			created_at datetime NOT NULL
		)`,
		`CREATE TABLE workflow_app_logs (
			id text PRIMARY KEY,
			tenant_id text NOT NULL,
			app_id text NOT NULL,
			workflow_id text NOT NULL,
			workflow_run_id text NOT NULL,
			created_from text NOT NULL,
			created_by_role text NOT NULL,
			created_by text NOT NULL,
			created_at datetime NOT NULL
		)`,
		`CREATE TABLE end_users (
			id text PRIMARY KEY,
			tenant_id text NOT NULL,
			app_id text,
			type text NOT NULL,
			external_user_id text,
			name text,
			is_anonymous bool NOT NULL DEFAULT true,
			session_id text NOT NULL DEFAULT '',
			created_at datetime,
			updated_at datetime
		)`,
		`CREATE TABLE messages (
			id text PRIMARY KEY,
			app_id text NOT NULL,
			message_tokens integer NOT NULL DEFAULT 0,
			answer_tokens integer NOT NULL DEFAULT 0,
			provider_response_latency real NOT NULL DEFAULT 0,
			status text NOT NULL DEFAULT 'normal',
			error text,
			invoke_from text,
			from_end_user_id text,
			from_account_id text,
			created_at datetime NOT NULL,
			workflow_run_id text,
			app_mode text
		)`,
	} {
		_, err := db.ExecContext(t.Context(), statement)
		require.NoError(t, err)
	}
}

func (f *builtInInteractionFixture) seedApp(t *testing.T, id, tenantID uuid.UUID, mode string) {
	t.Helper()
	_, err := f.db.ExecContext(t.Context(),
		"INSERT INTO apps (id, tenant_id, name, mode) VALUES (?, ?, ?, ?)",
		id.String(), tenantID.String(), id.String(), mode,
	)
	require.NoError(t, err)
}

func (f *builtInInteractionFixture) seedEndUser(
	t *testing.T,
	id, tenantID, appID uuid.UUID,
	typ string,
) {
	t.Helper()
	now := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, f.client.DifyEndUser.Create().
		SetID(id).
		SetTenantID(tenantID.String()).
		SetAppID(appID.String()).
		SetType(typ).
		SetName(id.String()).
		SetExternalUserID(id.String()).
		SetIsAnonymous(true).
		SetSessionID(id.String()).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		Exec(t.Context()))
}

type builtInWorkflowRunSeed struct {
	ID            uuid.UUID
	TenantID      uuid.UUID
	AppID         uuid.UUID
	WorkflowID    uuid.UUID
	Status        string
	Error         string
	CreatedBy     uuid.UUID
	CreatedRole   biz.AppRunnerLogCreatedByRole
	CreatedFrom   string
	TriggeredFrom string
	CreatedAt     time.Time
}

func (f *builtInInteractionFixture) seedWorkflowRun(t *testing.T, seed builtInWorkflowRunSeed) {
	t.Helper()
	triggeredFrom := seed.TriggeredFrom
	if triggeredFrom == "" {
		triggeredFrom = builtInTriggeredFromAppRun
	}
	create := f.client.WorkflowRun.Create().
		SetID(seed.ID).
		SetTenantID(seed.TenantID).
		SetAppID(seed.AppID).
		SetWorkflowID(seed.WorkflowID).
		SetType("chat").
		SetTriggeredFrom(triggeredFrom).
		SetStatus(seed.Status).
		SetCreatedByRole(string(seed.CreatedRole)).
		SetCreatedBy(seed.CreatedBy).
		SetCreatedAt(seed.CreatedAt)
	if seed.Error != "" {
		create.SetError(seed.Error)
	}
	require.NoError(t, create.Exec(t.Context()))
	if seed.CreatedFrom == "" {
		return
	}
	require.NoError(t, f.client.WorkflowAppLog.Create().
		SetTenantID(seed.TenantID).
		SetAppID(seed.AppID).
		SetWorkflowID(seed.WorkflowID).
		SetWorkflowRunID(seed.ID).
		SetCreatedFrom(seed.CreatedFrom).
		SetCreatedByRole(string(seed.CreatedRole)).
		SetCreatedBy(seed.CreatedBy).
		SetCreatedAt(seed.CreatedAt).
		Exec(t.Context()))
}

func TestBuiltInAppRunnerLogRepo_UsesCompleteDifySourceVocabulary(t *testing.T) {
	f := newBuiltInInteractionFixture(t)
	at := time.Date(2026, 8, 30, 12, 0, 0, 0, time.UTC)
	tenantID, appID, actorID := uuid.New(), uuid.New(), uuid.New()
	f.seedApp(t, appID, tenantID, "workflow")

	want := map[biz.AppRunnerLogSource]uuid.UUID{}
	for i, createdFrom := range workflowAppLogCreatedFromValues {
		id := uuid.New()
		want[workflowAppLogSource[createdFrom]] = id
		f.seedWorkflowRun(t, builtInWorkflowRunSeed{
			ID: id, TenantID: tenantID, AppID: appID, WorkflowID: uuid.New(), Status: "succeeded",
			CreatedBy: actorID, CreatedRole: biz.AppRunnerLogCreatedByRoleEndUser,
			CreatedFrom: createdFrom, CreatedAt: at.Add(time.Duration(i) * time.Minute),
		})
	}
	for i, triggeredFrom := range []string{"debugging", "webhook"} {
		id := uuid.New()
		source := biz.AppRunnerLogSourceDebugger
		if triggeredFrom == "webhook" {
			source = biz.AppRunnerLogSourceTrigger
		}
		want[source] = id
		f.seedWorkflowRun(t, builtInWorkflowRunSeed{
			ID: id, TenantID: tenantID, AppID: appID, WorkflowID: uuid.New(), Status: "succeeded",
			CreatedBy: actorID, CreatedRole: biz.AppRunnerLogCreatedByRoleAccount,
			TriggeredFrom: triggeredFrom, CreatedAt: at.Add(time.Duration(i+4) * time.Minute),
		})
	}
	for i, invokeFrom := range supportedInvokeFromValues() {
		id := uuid.New()
		if _, exists := want[mustAppRunnerLogSource(t, invokeFrom)]; !exists {
			want[mustAppRunnerLogSource(t, invokeFrom)] = id
		}
		f.seedMessage(t, builtInMessageSeed{
			ID: id, AppID: appID, AppMode: builtInMessageMode("chat"), Status: "normal",
			InvokeFrom: invokeFrom, FromEndUserID: &actorID, CreatedAt: at.Add(time.Duration(i+10) * time.Minute),
		})
	}
	f.seedMessage(t, builtInMessageSeed{
		ID: uuid.New(), AppID: appID, AppMode: builtInMessageMode("chat"), Status: "normal",
		InvokeFrom: "published", FromEndUserID: &actorID, CreatedAt: at.Add(30 * time.Minute),
	})
	f.seedWorkflowRun(t, builtInWorkflowRunSeed{
		ID: uuid.New(), TenantID: tenantID, AppID: appID, WorkflowID: uuid.New(), Status: "succeeded",
		CreatedBy: actorID, CreatedRole: biz.AppRunnerLogCreatedByRoleAccount,
		TriggeredFrom: "rag-pipeline-run", CreatedAt: at.Add(31 * time.Minute),
	})

	for source := range want {
		selector := builtInInteractionSelector(at)
		selector.SourceIn = []biz.AppRunnerLogSource{source}
		rows, err := f.repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{Selector: selector, Limit: 20})
		require.NoError(t, err)
		require.NotEmpty(t, rows)
		for _, row := range rows {
			require.Equal(t, source, row.Source)
		}
	}
	count, err := f.repo.Count(t.Context(), builtInInteractionSelector(at))
	require.NoError(t, err)
	require.Equal(t, int64(len(workflowAppLogCreatedFromValues)+2+len(supportedInvokeFromValues())), count)
}

func mustAppRunnerLogSource(t *testing.T, invokeFrom string) biz.AppRunnerLogSource {
	t.Helper()
	source, err := appRunnerLogSourceOf(invokeFrom)
	require.NoError(t, err)
	return source
}

type builtInMessageSeed struct {
	ID                      uuid.UUID
	AppID                   uuid.UUID
	AppMode                 *string
	WorkflowRunID           *uuid.UUID
	Status                  string
	Error                   string
	ProviderResponseLatency float64
	MessageTokens           int64
	AnswerTokens            int64
	InvokeFrom              string
	FromEndUserID           *uuid.UUID
	FromAccountID           *uuid.UUID
	CreatedAt               time.Time
}

func (f *builtInInteractionFixture) seedMessage(t *testing.T, seed builtInMessageSeed) {
	t.Helper()
	_, err := f.db.ExecContext(t.Context(), `
		INSERT INTO messages (
			id, app_id, app_mode, workflow_run_id, status, error,
			provider_response_latency, message_tokens, answer_tokens,
			invoke_from, from_end_user_id, from_account_id, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		seed.ID.String(), seed.AppID.String(), nullableString(seed.AppMode), nullableUUID(seed.WorkflowRunID),
		seed.Status, seed.Error, seed.ProviderResponseLatency, seed.MessageTokens, seed.AnswerTokens,
		seed.InvokeFrom, nullableUUID(seed.FromEndUserID), nullableUUID(seed.FromAccountID), seed.CreatedAt,
	)
	require.NoError(t, err)
}

func nullableString(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableUUID(value *uuid.UUID) any {
	if value == nil {
		return nil
	}
	return value.String()
}

func builtInMessageMode(mode string) *string {
	return &mode
}

func builtInInteractionIDs(rows []*biz.AppRunnerLogEntry) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids
}

func builtInInteractionRowsByID(rows []*biz.AppRunnerLogEntry) map[uuid.UUID]*biz.AppRunnerLogEntry {
	byID := make(map[uuid.UUID]*biz.AppRunnerLogEntry, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	return byID
}

func builtInInteractionSelector(at time.Time) biz.AppRunnerLogSelector {
	return biz.AppRunnerLogSelector{
		Since: at.Add(-24 * time.Hour),
		Until: at.Add(24 * time.Hour),
	}
}

func TestBuiltInAppRunnerLogRepo_ListKeysetPartitionsAdvancedChatByWorkflowRun(t *testing.T) {
	f := newBuiltInInteractionFixture(t)
	at := time.Date(2026, 8, 30, 12, 0, 0, 0, time.UTC)
	tenantID, appID, endUserID := uuid.New(), uuid.New(), uuid.New()
	f.seedApp(t, appID, tenantID, "advanced-chat")
	f.seedEndUser(t, endUserID, tenantID, appID, "browser")

	workflowRunID := uuid.New()
	f.seedWorkflowRun(t, builtInWorkflowRunSeed{
		ID: workflowRunID, TenantID: tenantID, AppID: appID, WorkflowID: uuid.New(),
		Status: "succeeded", CreatedBy: endUserID, CreatedRole: biz.AppRunnerLogCreatedByRoleEndUser,
		CreatedAt: at.Add(time.Minute),
	})
	f.seedMessage(t, builtInMessageSeed{
		ID: uuid.New(), AppID: appID, AppMode: builtInMessageMode("advanced-chat"),
		WorkflowRunID: &workflowRunID, Status: "normal", InvokeFrom: "web-app",
		FromEndUserID: &endUserID, CreatedAt: at.Add(time.Minute),
	})
	standaloneMessageID := uuid.New()
	f.seedMessage(t, builtInMessageSeed{
		ID: standaloneMessageID, AppID: appID, AppMode: builtInMessageMode("advanced-chat"),
		Status: "normal", InvokeFrom: "web-app", FromEndUserID: &endUserID, CreatedAt: at,
	})

	rows, err := f.repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector: builtInInteractionSelector(at), Limit: 10,
	})

	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{workflowRunID, standaloneMessageID}, builtInInteractionIDs(rows))
}

func TestBuiltInAppRunnerLogRepo_ListKeysetAttributesChatflowRunsThroughMessages(t *testing.T) {
	f := newBuiltInInteractionFixture(t)
	at := time.Date(2026, 8, 30, 12, 0, 0, 0, time.UTC)
	tenantID, appID, endUserID := uuid.New(), uuid.New(), uuid.New()
	f.seedApp(t, appID, tenantID, "advanced-chat")
	f.seedEndUser(t, endUserID, tenantID, appID, "service-api")

	serviceAPIRunID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	webAppRunID := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	invokeFromByRun := map[uuid.UUID]string{serviceAPIRunID: "service-api", webAppRunID: "web-app"}
	for _, runID := range []uuid.UUID{serviceAPIRunID, webAppRunID} {
		f.seedWorkflowRun(t, builtInWorkflowRunSeed{
			ID: runID, TenantID: tenantID, AppID: appID, WorkflowID: uuid.New(), Status: "succeeded",
			CreatedBy: endUserID, CreatedRole: biz.AppRunnerLogCreatedByRoleEndUser, CreatedAt: at,
		})
		f.seedMessage(t, builtInMessageSeed{
			ID: uuid.New(), AppID: appID, AppMode: builtInMessageMode("advanced-chat"), WorkflowRunID: &runID,
			Status: "normal", InvokeFrom: invokeFromByRun[runID], FromEndUserID: &endUserID,
			CreatedAt: at.Add(-time.Second),
		})
	}

	rows, err := f.repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector: builtInInteractionSelector(at), Direction: biz.AppRunnerLogOldestFirst, Limit: 10,
	})

	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{serviceAPIRunID, webAppRunID}, builtInInteractionIDs(rows))
	for _, row := range rows {
		require.Equal(t, endUserID.String(), row.CreatedBy)
		require.Equal(t, biz.AppRunnerLogCreatedByRoleEndUser, row.CreatedByRole)
		require.Equal(t, mustAppRunnerLogSource(t, invokeFromByRun[row.ID]), row.Source)
	}

	selector := builtInInteractionSelector(at)
	selector.SourceIn = []biz.AppRunnerLogSource{biz.AppRunnerLogSourceServiceAPI}
	filtered, err := f.repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{Selector: selector, Limit: 10})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{serviceAPIRunID}, builtInInteractionIDs(filtered))
	count, err := f.repo.Count(t.Context(), selector)
	require.NoError(t, err)
	require.Equal(t, int64(1), count)
}

func TestBuiltInAppRunnerLogRepo_ListKeysetUsesLinkedMessageError(t *testing.T) {
	f := newBuiltInInteractionFixture(t)
	at := time.Date(2026, 8, 30, 12, 0, 0, 0, time.UTC)
	tenantID, appID, endUserID := uuid.New(), uuid.New(), uuid.New()
	f.seedApp(t, appID, tenantID, "advanced-chat")
	f.seedEndUser(t, endUserID, tenantID, appID, "browser")

	workflowRunID := uuid.New()
	f.seedWorkflowRun(t, builtInWorkflowRunSeed{
		ID: workflowRunID, TenantID: tenantID, AppID: appID, WorkflowID: uuid.New(),
		Status: "failed", CreatedBy: endUserID, CreatedRole: biz.AppRunnerLogCreatedByRoleEndUser,
		CreatedAt: at,
	})
	f.seedMessage(t, builtInMessageSeed{
		ID: uuid.New(), AppID: appID, AppMode: builtInMessageMode("advanced-chat"),
		WorkflowRunID: &workflowRunID, Status: "error", Error: "model provider request failed",
		InvokeFrom: "web-app", FromEndUserID: &endUserID, CreatedAt: at,
	})

	rows, err := f.repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector: builtInInteractionSelector(at), Limit: 10,
	})

	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, workflowRunID, rows[0].ID)
	require.Equal(t, "model provider request failed", rows[0].WorkflowError)
}

func TestBuiltInAppRunnerLogRepo_ListKeysetMapsMessageFields(t *testing.T) {
	f := newBuiltInInteractionFixture(t)
	at := time.Date(2026, 8, 30, 12, 0, 0, 0, time.UTC)
	tenantID, appID := uuid.New(), uuid.New()
	endUserID, accountID := uuid.New(), uuid.New()
	f.seedApp(t, appID, tenantID, "chat")

	normalID := uuid.New()
	f.seedMessage(t, builtInMessageSeed{
		ID: normalID, AppID: appID, AppMode: builtInMessageMode("chat"), Status: "normal",
		ProviderResponseLatency: 1.25, MessageTokens: 11, AnswerTokens: 7,
		InvokeFrom: "web-app", FromEndUserID: &endUserID, CreatedAt: at.Add(3 * time.Minute),
	})
	errorID := uuid.New()
	f.seedMessage(t, builtInMessageSeed{
		ID: errorID, AppID: appID, AppMode: builtInMessageMode("chat"), Status: "error",
		Error: "provider rejected request", InvokeFrom: "service-api", FromAccountID: &accountID,
		CreatedAt: at.Add(2 * time.Minute),
	})
	pausedID := uuid.New()
	f.seedMessage(t, builtInMessageSeed{
		ID: pausedID, AppID: appID, AppMode: builtInMessageMode("chat"), Status: "paused",
		InvokeFrom: "debugger", FromEndUserID: &endUserID, CreatedAt: at.Add(time.Minute),
	})
	nonEmptyErrorID := uuid.New()
	f.seedMessage(t, builtInMessageSeed{
		ID: nonEmptyErrorID, AppID: appID, AppMode: builtInMessageMode("chat"), Status: "normal",
		Error: "stream disconnected", InvokeFrom: "web-app", FromEndUserID: &endUserID, CreatedAt: at,
	})

	rows, err := f.repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector: builtInInteractionSelector(at), Limit: 10,
	})

	require.NoError(t, err)
	require.Len(t, rows, 4)
	byID := builtInInteractionRowsByID(rows)
	normal := byID[normalID]
	require.Equal(t, biz.AppRunnerLogStatusSucceeded, normal.WorkflowStatus)
	require.Equal(t, 1.25, normal.WorkflowDurationSeconds)
	require.Equal(t, int64(18), normal.WorkflowTotalTokens)
	require.Equal(t, appID, normal.AppID)
	require.Equal(t, tenantID.String(), normal.TenantID)
	require.Equal(t, endUserID.String(), normal.CreatedBy)
	require.Equal(t, biz.AppRunnerLogCreatedByRoleEndUser, normal.CreatedByRole)
	require.Equal(t, biz.AppRunnerLogSourceWebApp, normal.Source)
	require.Equal(t, normal.Timestamp, normal.CreatedAt)
	require.Empty(t, normal.WorkflowID)
	require.Empty(t, normal.RevisionID)
	require.Empty(t, normal.TraceID)
	versions, err := f.repo.Versions(t.Context(), rows)
	require.NoError(t, err)
	require.Empty(t, versions)

	failed := byID[errorID]
	require.Equal(t, biz.AppRunnerLogStatusFailed, failed.WorkflowStatus)
	require.Equal(t, accountID.String(), failed.CreatedBy)
	require.Equal(t, biz.AppRunnerLogCreatedByRoleAccount, failed.CreatedByRole)
	require.Equal(t, biz.AppRunnerLogSourceServiceAPI, failed.Source)
	require.Equal(t, "provider rejected request", failed.WorkflowError)

	require.Equal(t, biz.AppRunnerLogStatusPaused, byID[pausedID].WorkflowStatus)
	require.Equal(t, biz.AppRunnerLogSourceDebugger, byID[pausedID].Source)
	require.Equal(t, biz.AppRunnerLogStatusFailed, byID[nonEmptyErrorID].WorkflowStatus)
	require.Equal(t, "stream disconnected", byID[nonEmptyErrorID].WorkflowError)
}

func TestBuiltInAppRunnerLogRepo_ListKeysetIncludesOnlyMessageAppModes(t *testing.T) {
	f := newBuiltInInteractionFixture(t)
	at := time.Date(2026, 8, 30, 12, 0, 0, 0, time.UTC)
	tenantID, appID, endUserID := uuid.New(), uuid.New(), uuid.New()
	f.seedApp(t, appID, tenantID, "chat")

	want := make([]uuid.UUID, 0, 3)
	for i, mode := range []string{"completion", "agent-chat", "agent"} {
		id := uuid.New()
		want = append(want, id)
		f.seedMessage(t, builtInMessageSeed{
			ID: id, AppID: appID, AppMode: builtInMessageMode(mode), Status: "normal",
			InvokeFrom: "web-app", FromEndUserID: &endUserID, CreatedAt: at.Add(time.Duration(i) * time.Minute),
		})
	}
	f.seedMessage(t, builtInMessageSeed{
		ID: uuid.New(), AppID: appID, Status: "normal", InvokeFrom: "web-app",
		FromEndUserID: &endUserID, CreatedAt: at.Add(4 * time.Minute),
	})
	f.seedMessage(t, builtInMessageSeed{
		ID: uuid.New(), AppID: appID, AppMode: builtInMessageMode("future-mode"), Status: "normal",
		InvokeFrom: "web-app", FromEndUserID: &endUserID, CreatedAt: at.Add(5 * time.Minute),
	})

	rows, err := f.repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector: builtInInteractionSelector(at), Limit: 10,
	})

	require.NoError(t, err)
	require.ElementsMatch(t, want, builtInInteractionIDs(rows))
}

func TestBuiltInAppRunnerLogRepo_ListKeysetFiltersWorkflowAndMessageRows(t *testing.T) {
	f := newBuiltInInteractionFixture(t)
	at := time.Date(2026, 8, 30, 12, 0, 0, 0, time.UTC)
	tenantA, tenantB := uuid.New(), uuid.New()
	appA, appB, appC := uuid.New(), uuid.New(), uuid.New()
	accountID, endUserA, endUserB := uuid.New(), uuid.New(), uuid.New()
	f.seedApp(t, appA, tenantA, "chat")
	f.seedApp(t, appB, tenantA, "chat")
	f.seedApp(t, appC, tenantB, "advanced-chat")
	_, err := f.db.ExecContext(t.Context(), "UPDATE apps SET name = ? WHERE id = ?", "Customer Support", appA.String())
	require.NoError(t, err)
	_, err = f.db.ExecContext(t.Context(), "UPDATE apps SET name = ? WHERE id = ?", "Risk Review", appB.String())
	require.NoError(t, err)
	_, err = f.db.ExecContext(t.Context(), "UPDATE apps SET name = ? WHERE id = ?", "Operations", appC.String())
	require.NoError(t, err)
	f.seedEndUser(t, endUserA, tenantA, appA, "browser")
	f.seedEndUser(t, endUserB, tenantB, appC, "service-api")

	serviceAPIMessageID := uuid.New()
	f.seedMessage(t, builtInMessageSeed{
		ID: serviceAPIMessageID, AppID: appA, AppMode: builtInMessageMode("chat"), Status: "normal",
		InvokeFrom: "service-api", FromAccountID: &accountID, CreatedAt: at.Add(5 * time.Minute),
	})
	failedWebAppMessageID := uuid.New()
	f.seedMessage(t, builtInMessageSeed{
		ID: failedWebAppMessageID, AppID: appB, AppMode: builtInMessageMode("chat"), Status: "error",
		InvokeFrom: "web-app", FromEndUserID: &endUserA, CreatedAt: at.Add(4 * time.Minute),
	})
	pausedOtherMessageID := uuid.New()
	f.seedMessage(t, builtInMessageSeed{
		ID: pausedOtherMessageID, AppID: appC, AppMode: builtInMessageMode("agent"), Status: "paused",
		InvokeFrom: "debugger", FromEndUserID: &endUserB, CreatedAt: at.Add(3 * time.Minute),
	})
	runningWorkflowID := uuid.New()
	f.seedWorkflowRun(t, builtInWorkflowRunSeed{
		ID: runningWorkflowID, TenantID: tenantB, AppID: appC, WorkflowID: uuid.New(), Status: "running",
		CreatedBy: endUserB, CreatedRole: biz.AppRunnerLogCreatedByRoleEndUser, CreatedFrom: "service-api",
		CreatedAt: at.Add(2 * time.Minute),
	})
	stoppedWorkflowID := uuid.New()
	f.seedWorkflowRun(t, builtInWorkflowRunSeed{
		ID: stoppedWorkflowID, TenantID: tenantA, AppID: appA, WorkflowID: uuid.New(), Status: "stopped",
		CreatedBy: endUserA, CreatedRole: biz.AppRunnerLogCreatedByRoleEndUser, CreatedFrom: "web-app",
		CreatedAt: at.Add(time.Minute),
	})

	base := builtInInteractionSelector(at)
	tests := map[string]struct {
		selector biz.AppRunnerLogSelector
		want     []uuid.UUID
	}{
		"workspace": {
			selector: withBuiltInSelector(base, func(s *biz.AppRunnerLogSelector) {
				s.WorkspaceIDIn = []string{tenantB.String()}
			}),
			want: []uuid.UUID{pausedOtherMessageID, runningWorkflowID},
		},
		"app": {
			selector: withBuiltInSelector(base, func(s *biz.AppRunnerLogSelector) {
				s.AppIDIn = []uuid.UUID{appA}
			}),
			want: []uuid.UUID{serviceAPIMessageID, stoppedWorkflowID},
		},
		"app name": {
			selector: withBuiltInSelector(base, func(s *biz.AppRunnerLogSelector) {
				s.AppNameContains = "support"
			}),
			want: []uuid.UUID{serviceAPIMessageID, stoppedWorkflowID},
		},
		"operator": {
			selector: withBuiltInSelector(base, func(s *biz.AppRunnerLogSelector) {
				s.CreatedByEquals = accountID.String()
			}),
			want: []uuid.UUID{serviceAPIMessageID},
		},
		"web app source": {
			selector: withBuiltInSelector(base, func(s *biz.AppRunnerLogSelector) {
				s.SourceIn = []biz.AppRunnerLogSource{biz.AppRunnerLogSourceWebApp}
			}),
			want: []uuid.UUID{failedWebAppMessageID, stoppedWorkflowID},
		},
		"service api source": {
			selector: withBuiltInSelector(base, func(s *biz.AppRunnerLogSelector) {
				s.SourceIn = []biz.AppRunnerLogSource{biz.AppRunnerLogSourceServiceAPI}
			}),
			want: []uuid.UUID{serviceAPIMessageID, runningWorkflowID},
		},
		"debugger source": {
			selector: withBuiltInSelector(base, func(s *biz.AppRunnerLogSelector) {
				s.SourceIn = []biz.AppRunnerLogSource{biz.AppRunnerLogSourceDebugger}
			}),
			want: []uuid.UUID{pausedOtherMessageID},
		},
		"failed status": {
			selector: withBuiltInSelector(base, func(s *biz.AppRunnerLogSelector) {
				s.StatusIn = []biz.AppRunnerLogStatus{biz.AppRunnerLogStatusFailed}
			}),
			want: []uuid.UUID{failedWebAppMessageID},
		},
		"running status": {
			selector: withBuiltInSelector(base, func(s *biz.AppRunnerLogSelector) {
				s.StatusIn = []biz.AppRunnerLogStatus{biz.AppRunnerLogStatusRunning}
			}),
			want: []uuid.UUID{runningWorkflowID},
		},
		"stopped status": {
			selector: withBuiltInSelector(base, func(s *biz.AppRunnerLogSelector) {
				s.StatusIn = []biz.AppRunnerLogStatus{biz.AppRunnerLogStatusStopped}
			}),
			want: []uuid.UUID{stoppedWorkflowID},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			rows, err := f.repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
				Selector: test.selector, Limit: 10,
			})
			require.NoError(t, err)
			require.ElementsMatch(t, test.want, builtInInteractionIDs(rows))
		})
	}
}

func withBuiltInSelector(
	base biz.AppRunnerLogSelector,
	mutate func(*biz.AppRunnerLogSelector),
) biz.AppRunnerLogSelector {
	mutate(&base)
	return base
}

func TestBuiltInAppRunnerLogRepo_ListKeysetWalksInterleavedSourcesBothWays(t *testing.T) {
	f := newBuiltInInteractionFixture(t)
	at := time.Date(2026, 8, 30, 12, 0, 0, 0, time.UTC)
	tenantID, appID, endUserID := uuid.New(), uuid.New(), uuid.New()
	f.seedApp(t, appID, tenantID, "advanced-chat")
	f.seedEndUser(t, endUserID, tenantID, appID, "browser")
	ids := []uuid.UUID{
		uuid.MustParse("00000000-0000-0000-0000-000000000001"),
		uuid.MustParse("00000000-0000-0000-0000-000000000002"),
		uuid.MustParse("00000000-0000-0000-0000-000000000003"),
		uuid.MustParse("00000000-0000-0000-0000-000000000004"),
	}
	f.seedMessage(t, builtInMessageSeed{
		ID: ids[0], AppID: appID, AppMode: builtInMessageMode("chat"), Status: "normal",
		InvokeFrom: "web-app", FromEndUserID: &endUserID, CreatedAt: at,
	})
	f.seedWorkflowRun(t, builtInWorkflowRunSeed{
		ID: ids[1], TenantID: tenantID, AppID: appID, WorkflowID: uuid.New(), Status: "succeeded",
		CreatedBy: endUserID, CreatedRole: biz.AppRunnerLogCreatedByRoleEndUser, CreatedFrom: "web-app", CreatedAt: at,
	})
	f.seedMessage(t, builtInMessageSeed{
		ID: ids[2], AppID: appID, AppMode: builtInMessageMode("agent-chat"), Status: "normal",
		InvokeFrom: "web-app", FromEndUserID: &endUserID, CreatedAt: at,
	})
	f.seedWorkflowRun(t, builtInWorkflowRunSeed{
		ID: ids[3], TenantID: tenantID, AppID: appID, WorkflowID: uuid.New(), Status: "succeeded",
		CreatedBy: endUserID, CreatedRole: biz.AppRunnerLogCreatedByRoleEndUser, CreatedFrom: "web-app", CreatedAt: at,
	})
	selector := builtInInteractionSelector(at)

	newest, err := f.repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector: selector, Direction: biz.AppRunnerLogNewestFirst, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{ids[3], ids[2]}, builtInInteractionIDs(newest))

	older, err := f.repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector: selector, Direction: biz.AppRunnerLogNewestFirst,
		Cursor: &biz.AppRunnerLogCursor{Timestamp: newest[1].Timestamp, ID: newest[1].ID}, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{ids[1], ids[0]}, builtInInteractionIDs(older))

	oldest, err := f.repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector: selector, Direction: biz.AppRunnerLogOldestFirst, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{ids[0], ids[1]}, builtInInteractionIDs(oldest))

	newer, err := f.repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector: selector, Direction: biz.AppRunnerLogOldestFirst,
		Cursor: &biz.AppRunnerLogCursor{Timestamp: oldest[1].Timestamp, ID: oldest[1].ID}, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{ids[2], ids[3]}, builtInInteractionIDs(newer))
}

func TestBuiltInAppRunnerLogRepo_CountIncludesMessagesWithoutDoubleCountingAdvancedChat(t *testing.T) {
	f := newBuiltInInteractionFixture(t)
	at := time.Date(2026, 8, 30, 12, 0, 0, 0, time.UTC)
	tenantID, appID, endUserID := uuid.New(), uuid.New(), uuid.New()
	f.seedApp(t, appID, tenantID, "advanced-chat")
	f.seedEndUser(t, endUserID, tenantID, appID, "browser")
	workflowRunID := uuid.New()
	f.seedWorkflowRun(t, builtInWorkflowRunSeed{
		ID: workflowRunID, TenantID: tenantID, AppID: appID, WorkflowID: uuid.New(), Status: "succeeded",
		CreatedBy: endUserID, CreatedRole: biz.AppRunnerLogCreatedByRoleEndUser, CreatedAt: at.Add(3 * time.Minute),
	})
	f.seedMessage(t, builtInMessageSeed{
		ID: uuid.New(), AppID: appID, AppMode: builtInMessageMode("advanced-chat"), WorkflowRunID: &workflowRunID,
		Status: "normal", InvokeFrom: "web-app", FromEndUserID: &endUserID, CreatedAt: at.Add(3 * time.Minute),
	})
	f.seedMessage(t, builtInMessageSeed{
		ID: uuid.New(), AppID: appID, AppMode: builtInMessageMode("chat"), Status: "normal",
		InvokeFrom: "web-app", FromEndUserID: &endUserID, CreatedAt: at.Add(2 * time.Minute),
	})
	f.seedMessage(t, builtInMessageSeed{
		ID: uuid.New(), AppID: appID, AppMode: builtInMessageMode("completion"), Status: "normal",
		Error: "model unavailable", InvokeFrom: "service-api", FromEndUserID: &endUserID,
		CreatedAt: at.Add(time.Minute),
	})
	f.seedMessage(t, builtInMessageSeed{
		ID: uuid.New(), AppID: uuid.New(), AppMode: builtInMessageMode("chat"), Status: "normal",
		InvokeFrom: "web-app", FromEndUserID: &endUserID, CreatedAt: at,
	})
	selector := builtInInteractionSelector(at)

	total, err := f.repo.Count(t.Context(), selector)
	require.NoError(t, err)
	require.Equal(t, int64(3), total)

	selector.StatusIn = []biz.AppRunnerLogStatus{biz.AppRunnerLogStatusFailed}
	failed, err := f.repo.Count(t.Context(), selector)
	require.NoError(t, err)
	require.Equal(t, int64(1), failed)
}
