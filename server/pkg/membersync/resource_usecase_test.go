package membersync

import (
	"context"
	stdsql "database/sql"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

type syncFn func(uc *MemberResourceUsecase, ctx context.Context, client data.DifyClient, workspaceID, memberID, ownerID uuid.UUID) error

type scopedTable struct {
	table         string
	scopeColumn   string
	scope         func(w workspaceFixture) string
	accountColumn string
	hasRole       bool
	sync          syncFn
}

type workspaceFixture struct {
	id, appID, messageID, documentID string
}

func newWorkspaceFixture() workspaceFixture {
	return workspaceFixture{uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()}
}

func byApp(w workspaceFixture) string       { return w.appID }
func byMessage(w workspaceFixture) string   { return w.messageID }
func byDocument(w workspaceFixture) string  { return w.documentID }
func byWorkspace(w workspaceFixture) string { return w.id }

var scopedTables = []scopedTable{
	{"document_pipeline_execution_logs", "document_id", byDocument, "created_by", false, (*MemberResourceUsecase).syncDocumentPipelineExecutionLogsEditor},
	{"conversations", "app_id", byApp, "from_account_id", false, (*MemberResourceUsecase).syncConversationsEditor},
	{"message_files", "message_id", byMessage, "created_by", true, (*MemberResourceUsecase).syncMessageFilesEditor},
	{"messages", "app_id", byApp, "from_account_id", false, (*MemberResourceUsecase).syncMessagesEditor},
	{"message_annotations", "app_id", byApp, "account_id", false, (*MemberResourceUsecase).syncMessageAnnotationsEditor},
	{"message_agent_thoughts", "message_id", byMessage, "created_by", true, (*MemberResourceUsecase).syncMessageAgentThoughtsEditor},
	{"upload_files", "tenant_id", byWorkspace, "created_by", true, (*MemberResourceUsecase).syncUploadFilesEditor},
	{"saved_messages", "app_id", byApp, "created_by", true, (*MemberResourceUsecase).syncSavedMessagesEditor},
	{"pinned_conversations", "app_id", byApp, "created_by", true, (*MemberResourceUsecase).syncPinnedConversationsEditor},
	{"dataset_retriever_resources", "message_id", byMessage, "created_by", false, (*MemberResourceUsecase).syncDatasetRetrieverResourcesEditor},
	{"tool_published_apps", "app_id", byApp, "user_id", false, (*MemberResourceUsecase).syncToolPublishedAppsEditor},
}

// The Dify tables are skipped by ent migrations, so the test creates the columns the sync reads.
func createScopedTables(t *testing.T, db *stdsql.DB) {
	t.Helper()
	stmts := []string{
		"CREATE TABLE apps (id TEXT PRIMARY KEY, tenant_id TEXT)",
		"CREATE TABLE documents (id TEXT PRIMARY KEY, tenant_id TEXT)",
	}
	for _, st := range scopedTables {
		if st.table == "messages" {
			stmts = append(stmts, "CREATE TABLE messages (id TEXT PRIMARY KEY, app_id TEXT, from_account_id TEXT)")
			continue
		}
		role := ""
		if st.hasRole {
			role = ", created_by_role TEXT"
		}
		stmts = append(stmts, fmt.Sprintf("CREATE TABLE %s (id TEXT PRIMARY KEY, %s TEXT, %s TEXT%s)", st.table, st.scopeColumn, st.accountColumn, role))
	}
	for _, stmt := range stmts {
		_, err := db.Exec(stmt)
		require.NoError(t, err, stmt)
	}
}

func seedWorkspace(t *testing.T, db *stdsql.DB, w workspaceFixture, memberID string) {
	t.Helper()
	exec := func(query string, args ...any) {
		_, err := db.Exec(query, args...)
		require.NoError(t, err, query)
	}
	exec("INSERT INTO apps (id, tenant_id) VALUES ($1, $2)", w.appID, w.id)
	exec("INSERT INTO documents (id, tenant_id) VALUES ($1, $2)", w.documentID, w.id)
	exec("INSERT INTO messages (id, app_id, from_account_id) VALUES ($1, $2, $3)", w.messageID, w.appID, memberID)
	for _, st := range scopedTables {
		if st.table == "messages" {
			continue
		}
		if st.hasRole {
			exec(fmt.Sprintf("INSERT INTO %s (id, %s, %s, created_by_role) VALUES ($1, $2, $3, 'account')", st.table, st.scopeColumn, st.accountColumn), uuid.NewString(), st.scope(w), memberID)
			continue
		}
		exec(fmt.Sprintf("INSERT INTO %s (id, %s, %s) VALUES ($1, $2, $3)", st.table, st.scopeColumn, st.accountColumn), uuid.NewString(), st.scope(w), memberID)
	}
}

func accountIn(t *testing.T, db *stdsql.DB, st scopedTable, w workspaceFixture) string {
	t.Helper()
	var got string
	query := fmt.Sprintf("SELECT %s FROM %s WHERE %s = $1", st.accountColumn, st.table, st.scopeColumn)
	require.NoError(t, db.QueryRow(query, st.scope(w)).Scan(&got), st.table)
	return got
}

func TestSyncMemberDeletion_MovesOnlyTheWorkspaceRecordsToItsOwner(t *testing.T) {
	ds := testdb.New(t)
	client, err := data.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*ent.Client)(client).Close() })
	source, err := ds.GetSource()
	require.NoError(t, err)
	db, err := stdsql.Open(string(ds.GetDriver()), source)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	createScopedTables(t, db)
	memberID, firstOwner := uuid.New(), uuid.New()
	first, second := newWorkspaceFixture(), newWorkspaceFixture()
	seedWorkspace(t, db, first, memberID.String())
	seedWorkspace(t, db, second, memberID.String())

	uc := &MemberResourceUsecase{}
	ctx := context.Background()
	for _, st := range scopedTables {
		require.NoError(t, st.sync(uc, ctx, client, uuid.MustParse(first.id), memberID, firstOwner), st.table)
	}

	for _, st := range scopedTables {
		require.Equal(t, firstOwner.String(), accountIn(t, db, st, first), st.table)
		require.Equal(t, memberID.String(), accountIn(t, db, st, second), st.table)
	}
}
