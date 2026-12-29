package service

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

type consoleTestDB struct {
	dify       data.DifyClient
	enterprise data.EnterpriseClient
	accounts   account.MemberRepo
	workspaces workspace.WorkspaceRepo
	apps       app.DifyAppRepo
}

type consolePrincipalFixture struct {
	accountID uuid.UUID
	tenantID  uuid.UUID
}

func newConsoleTestDB(t *testing.T) *consoleTestDB {
	t.Helper()

	ds := testdb.NewUniqueTestDataSource()
	source, err := ds.GetSource()
	require.NoError(t, err)

	db, err := sql.Open("sqlite3", source)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`CREATE TABLE apps (
		id text PRIMARY KEY,
		tenant_id text NOT NULL,
		name text NOT NULL,
		description text DEFAULT '',
		mode text NOT NULL,
		icon_type text,
		icon text,
		icon_background text,
		app_model_config_id text,
		workflow_id text,
		status text DEFAULT 'normal',
		enable_site bool DEFAULT false,
		enable_api bool DEFAULT false,
		api_rpm integer DEFAULT 0,
		api_rph integer DEFAULT 0,
		is_demo bool DEFAULT false,
		is_public bool DEFAULT false,
		is_universal bool DEFAULT false,
		tracing text,
		max_active_requests integer,
		created_by text,
		created_at datetime,
		updated_by text,
		updated_at datetime,
		use_icon_as_answer_icon bool DEFAULT false
	)`)
	require.NoError(t, err)

	enterpriseClient, err := data.NewEnterpriseClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(enterpriseClient).Close() })
	difyClient, err := data.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*dify_ent.Client)(difyClient).Close() })

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return &consoleTestDB{
		dify:       difyClient,
		enterprise: enterpriseClient,
		accounts:   account.NewMemberRepo(difyClient, enterpriseClient, ds.GetDriver(), logger),
		workspaces: workspace.NewWorkspaceRepo(enterpriseClient, difyClient, logger),
		apps:       app.NewDifyAppRepo(difyClient, logger),
	}
}

func (db *consoleTestDB) seedPrincipal(t *testing.T, accountStatus, tenantStatus string) consolePrincipalFixture {
	t.Helper()

	ctx := context.Background()
	now := time.Now().UTC()
	member, err := db.dify.DifyAccount.Create().
		SetEmail(uuid.NewString() + "@example.com").
		SetName("Alice").
		SetPassword("password").
		SetPasswordSalt("salt").
		SetInterfaceLanguage("en-US").
		SetInterfaceTheme("light").
		SetTimezone("UTC").
		SetInitializedAt(now).
		SetStatus(accountStatus).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		SetLastActiveAt(now).
		Save(ctx)
	require.NoError(t, err)

	tenant, err := db.dify.Tenant.Create().
		SetName("Console Workspace").
		SetEncryptPublicKey("").
		SetStatus(tenantStatus).
		SetCustomConfig("{}").
		Save(ctx)
	require.NoError(t, err)

	_, err = db.dify.TenantAccountJoin.Create().
		SetTenantID(tenant.ID).
		SetAccountID(member.ID).
		SetRole(account.WorkspaceMemberRoleOwner.String()).
		SetInvitedBy(member.ID).
		SetCurrent(true).
		Save(ctx)
	require.NoError(t, err)

	return consolePrincipalFixture{accountID: member.ID, tenantID: tenant.ID}
}

func (db *consoleTestDB) seedApp(t *testing.T, tenantID uuid.UUID) uuid.UUID {
	t.Helper()

	row, err := db.dify.DifyApp.Create().
		SetTenantID(tenantID).
		SetName("Console App").
		SetMode("workflow").
		Save(context.Background())
	require.NoError(t, err)
	return row.ID
}

type staticCPULimiter struct{ limit int }

func (s staticCPULimiter) GetAppRunnerEnvCPULimit(context.Context) (int, error) {
	return s.limit, nil
}
