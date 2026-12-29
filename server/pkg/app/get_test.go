package app_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"testing"

	_ "github.com/mattn/go-sqlite3"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

// newAppTestClient builds a dify test client whose `apps` table is created
// explicitly: the DifyApp ent schema is annotated Skip:true (Dify owns the
// table), so ent's migrator does not create it.
func newAppTestClient(t *testing.T) data.DifyClient {
	t.Helper()
	ds := testdb.NewUniqueTestDataSource()
	source, err := ds.GetSource()
	require.NoError(t, err)

	db, err := sql.Open("sqlite3", source)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS apps (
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

	client, err := data.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	return client
}

func seedApp(t *testing.T, client data.DifyClient, tenantID uuid.UUID) uuid.UUID {
	return seedAppWithStatus(t, client, tenantID, "normal")
}

func seedAppWithStatus(t *testing.T, client data.DifyClient, tenantID uuid.UUID, status string) uuid.UUID {
	t.Helper()
	row, err := (*dify_ent.Client)(client).DifyApp.Create().
		SetTenantID(tenantID).
		SetName("support-bot").
		SetMode("workflow").
		SetIconType("emoji").
		SetIcon("🤖").
		SetIconBackground("#E4FBCC").
		SetStatus(status).
		Save(context.Background())
	require.NoError(t, err)
	return row.ID
}

func newAppRepo(t *testing.T, client data.DifyClient) app.DifyAppRepo {
	t.Helper()
	return app.NewDifyAppRepo(client, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestGet_ReturnsAppMetadata(t *testing.T) {
	client := newAppTestClient(t)
	repo := newAppRepo(t, client)

	tenantID := uuid.New()
	appID := seedApp(t, client, tenantID)

	got, err := repo.Get(context.Background(), tenantID, appID)
	require.NoError(t, err)
	assert.Equal(t, appID.String(), got.ID)
	assert.Equal(t, "support-bot", got.Name)
	assert.Equal(t, "workflow", got.Mode)
	assert.Equal(t, "emoji", got.IconType)
	assert.Equal(t, "🤖", got.Icon)
	assert.Equal(t, "#E4FBCC", got.IconBackground)
}

func TestGet_ScopedByTenant(t *testing.T) {
	client := newAppTestClient(t)
	repo := newAppRepo(t, client)

	appID := seedApp(t, client, uuid.New())

	_, err := repo.Get(context.Background(), uuid.New(), appID)
	require.Error(t, err)
	assert.True(t, errors.Is(err, app.ErrAppNotFound))
}

func TestGet_NotFound(t *testing.T) {
	client := newAppTestClient(t)
	repo := newAppRepo(t, client)

	_, err := repo.Get(context.Background(), uuid.New(), uuid.New())
	require.Error(t, err)
	assert.True(t, errors.Is(err, app.ErrAppNotFound))
}

func TestGetNormalByID_ReturnsCanonicalOwnership(t *testing.T) {
	client := newAppTestClient(t)
	repo := newAppRepo(t, client)

	tenantID := uuid.New()
	appID := seedApp(t, client, tenantID)

	normalApp, err := repo.GetNormalByID(t.Context(), appID)

	require.NoError(t, err)
	assert.Equal(t, tenantID, normalApp.TenantID)
	assert.Equal(t, "workflow", normalApp.Mode)
}

func TestGetNormalByID_ReturnsNotFoundForMissingOrNonNormalApp(t *testing.T) {
	for _, test := range []struct {
		name   string
		status string
	}{
		{name: "missing"},
		{name: "non-normal", status: "disabled"},
		{name: "deleted", status: "deleted"},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := newAppTestClient(t)
			repo := newAppRepo(t, client)
			appID := uuid.New()
			if test.status != "" {
				appID = seedAppWithStatus(t, client, uuid.New(), test.status)
			}

			_, err := repo.GetNormalByID(t.Context(), appID)

			require.ErrorIs(t, err, app.ErrAppNotFound)
		})
	}
}
