package data

import (
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestWebAppEndUserRepoGetOrCreateEndUserByType(t *testing.T) {
	testData, _ := newTestData(t)
	createDifyEndUsersTable(t, testData)
	repo := NewWebAppEndUserRepo(testData.DifyClient())
	params := biz.GetOrCreateEndUserByTypeParams{
		TenantID: uuid.New(), AppID: uuid.New(), Type: biz.EndUserTypeBrowser,
		UserID: uuid.NewString(), IsAnonymous: true,
	}
	createDifyApp(t, testData, params.TenantID, params.AppID)
	created, err := repo.GetOrCreateEndUserByType(t.Context(), params)
	require.NoError(t, err)
	reused, err := repo.GetOrCreateEndUserByType(t.Context(), params)
	require.NoError(t, err)

	require.Equal(t, created.ID, reused.ID)
	require.Equal(t, params.TenantID, created.TenantID)
	require.Equal(t, params.AppID, created.AppID)
	require.Equal(t, params.UserID, created.SessionID)
	require.True(t, created.IsAnonymous)
	var externalUserID sql.NullString
	require.NoError(t, testData.sqlDB.QueryRowContext(
		t.Context(),
		"SELECT external_user_id FROM end_users WHERE id = ?",
		created.ID,
	).Scan(&externalUserID))
	require.False(t, externalUserID.Valid)
}

func TestWebAppEndUserRepoReusesMatchingDifyIdentityRegardlessOfAnonymousFlag(t *testing.T) {
	testData, _ := newTestData(t)
	createDifyEndUsersTable(t, testData)
	repo := NewWebAppEndUserRepo(testData.DifyClient())
	params := biz.GetOrCreateEndUserByTypeParams{
		TenantID: uuid.New(), AppID: uuid.New(), Type: biz.EndUserTypeBrowser,
		UserID: "user@example.com", IsAnonymous: true,
	}
	createDifyApp(t, testData, params.TenantID, params.AppID)
	difyIdentity, err := repo.GetOrCreateEndUserByType(t.Context(), params)
	require.NoError(t, err)

	params.IsAnonymous = false
	environmentIdentity, err := repo.GetOrCreateEndUserByType(t.Context(), params)
	require.NoError(t, err)

	require.Equal(t, difyIdentity.ID, environmentIdentity.ID)
	require.True(t, environmentIdentity.IsAnonymous)
}

func TestWebAppEndUserRepoGetEndUserByIDIsScopedToApp(t *testing.T) {
	testData, _ := newTestData(t)
	createDifyEndUsersTable(t, testData)
	repo := NewWebAppEndUserRepo(testData.DifyClient())
	params := biz.GetOrCreateEndUserByTypeParams{
		TenantID: uuid.New(), AppID: uuid.New(), Type: biz.EndUserTypeBrowser,
		UserID: uuid.NewString(), IsAnonymous: true,
	}
	createDifyApp(t, testData, params.TenantID, params.AppID)
	created, err := repo.GetOrCreateEndUserByType(t.Context(), params)
	require.NoError(t, err)

	loaded, err := repo.GetEndUserByID(t.Context(), params.TenantID, params.AppID, created.ID)
	require.NoError(t, err)
	require.Equal(t, created.ID, loaded.ID)

	_, err = repo.GetEndUserByID(t.Context(), params.TenantID, uuid.New(), created.ID)
	require.Error(t, err)
}

func TestWebAppEndUserRepoGetOrCreateUsesOldestMatchingIdentity(t *testing.T) {
	testData, _ := newTestData(t)
	createDifyEndUsersTable(t, testData)
	repo := NewWebAppEndUserRepo(testData.DifyClient())
	client := testData.DifyClient()
	tenantID, appID := uuid.New(), uuid.New()
	createDifyApp(t, testData, tenantID, appID)
	sessionID := uuid.NewString()
	newerID, olderID := uuid.New(), uuid.New()

	for _, endUser := range []struct {
		id        uuid.UUID
		createdAt time.Time
	}{
		{newerID, time.Now()},
		{olderID, time.Now().Add(-time.Hour)},
	} {
		_, err := client.DifyEndUser.Create().
			SetID(endUser.id).
			SetTenantID(tenantID.String()).
			SetName("").
			SetAppID(appID.String()).
			SetType(string(biz.EndUserTypeBrowser)).
			SetExternalUserID(sessionID).
			SetIsAnonymous(true).
			SetSessionID(sessionID).
			SetCreatedAt(endUser.createdAt).
			SetUpdatedAt(endUser.createdAt).
			Save(t.Context())
		require.NoError(t, err)
	}

	loaded, err := repo.GetOrCreateEndUserByType(t.Context(), biz.GetOrCreateEndUserByTypeParams{
		TenantID: tenantID, AppID: appID, Type: biz.EndUserTypeBrowser,
		UserID: sessionID, IsAnonymous: true,
	})
	require.NoError(t, err)
	require.Equal(t, olderID, loaded.ID)
}

func TestWebAppEndUserRepoDoesNotCreateForMissingApp(t *testing.T) {
	testData, _ := newTestData(t)
	createDifyEndUsersTable(t, testData)
	repo := NewWebAppEndUserRepo(testData.DifyClient())

	_, err := repo.GetOrCreateEndUserByType(t.Context(), biz.GetOrCreateEndUserByTypeParams{
		TenantID: uuid.New(), AppID: uuid.New(), Type: biz.EndUserTypeBrowser,
		UserID: uuid.NewString(), IsAnonymous: true,
	})
	require.Error(t, err)
}

func createDifyEndUsersTable(t *testing.T, testData *testData) {
	t.Helper()
	_, err := testData.sqlDB.ExecContext(t.Context(), `
		CREATE TABLE apps (
			id char(36) PRIMARY KEY,
			tenant_id char(36) NOT NULL
		);
		CREATE TABLE end_users (
			id char(36) PRIMARY KEY,
			tenant_id varchar(255) NOT NULL,
			name varchar(255),
			app_id varchar(255) NOT NULL,
			type varchar(255) NOT NULL,
			external_user_id varchar(255),
			is_anonymous boolean NOT NULL,
			session_id varchar(255) NOT NULL,
			created_at datetime NOT NULL,
			updated_at datetime NOT NULL
		)
	`)
	require.NoError(t, err)
}

func createDifyApp(t *testing.T, testData *testData, tenantID, appID uuid.UUID) {
	t.Helper()
	_, err := testData.sqlDB.ExecContext(
		t.Context(),
		"INSERT INTO apps (id, tenant_id) VALUES (?, ?)",
		appID,
		tenantID,
	)
	require.NoError(t, err)
}
