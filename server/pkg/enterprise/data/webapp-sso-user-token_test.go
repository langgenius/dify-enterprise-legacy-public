package data

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

type webAppSSOUserTokenRepoTestFixture struct {
	ctx  context.Context
	data *Data
	repo biz.WebAppSSOUserTokenRepo
}

func newWebAppSSOUserTokenRepoTestFixture(t *testing.T) *webAppSSOUserTokenRepoTestFixture {
	t.Helper()

	ds := testdb.NewUniqueTestDataSource()
	enterpriseClient, err := basedata.NewEnterpriseClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(enterpriseClient).Close() })
	difyClient, err := basedata.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*dify_ent.Client)(difyClient).Close() })

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repoData, err := NewData(enterpriseClient, difyClient, ds.GetDriver(), logger)
	require.NoError(t, err)

	return &webAppSSOUserTokenRepoTestFixture{
		ctx:  context.Background(),
		data: repoData,
		repo: NewWebAppSSOUserTokenRepo(repoData, logger),
	}
}

func TestWebAppSSOUserTokenRepo_UpsertGetUpdateDelete(t *testing.T) {
	f := newWebAppSSOUserTokenRepoTestFixture(t)
	tenant, app, endUser := uuid.NewString(), uuid.NewString(), uuid.NewString()

	// insert
	require.NoError(t, f.repo.Upsert(f.ctx, &biz.WebAppSSOUserToken{
		TenantID: tenant, AppID: app, EndUserID: endUser,
		IdPRef: "web", Subject: "alice@example.com",
		EncryptedRefreshToken: "cipher-1",
	}))

	got, err := f.repo.GetByEndUser(f.ctx, tenant, app, endUser)
	require.NoError(t, err)
	require.Equal(t, "cipher-1", got.EncryptedRefreshToken)
	require.Equal(t, "web", got.IdPRef)
	require.Equal(t, "alice@example.com", got.Subject)

	// upsert again on the same key rotates the token, keeps one row
	require.NoError(t, f.repo.Upsert(f.ctx, &biz.WebAppSSOUserToken{
		TenantID: tenant, AppID: app, EndUserID: endUser,
		IdPRef: "web", EncryptedRefreshToken: "cipher-2",
	}))
	got2, err := f.repo.GetByEndUser(f.ctx, tenant, app, endUser)
	require.NoError(t, err)
	require.Equal(t, "cipher-2", got2.EncryptedRefreshToken)
	require.Equal(t, got.ID, got2.ID) // same row

	// UpdateRefreshToken by id
	require.NoError(t, f.repo.UpdateRefreshToken(f.ctx, got2.ID, "cipher-3"))
	got3, err := f.repo.GetByEndUser(f.ctx, tenant, app, endUser)
	require.NoError(t, err)
	require.Equal(t, "cipher-3", got3.EncryptedRefreshToken)

	// not found
	_, err = f.repo.GetByEndUser(f.ctx, tenant, app, uuid.NewString())
	require.ErrorIs(t, err, errors2.ErrorWebAppSSOUserTokenNotFound)

	// delete
	require.NoError(t, f.repo.DeleteByEndUser(f.ctx, tenant, app, endUser))
	_, err = f.repo.GetByEndUser(f.ctx, tenant, app, endUser)
	require.ErrorIs(t, err, errors2.ErrorWebAppSSOUserTokenNotFound)
}

func TestWebAppSSOUserTokenRepo_InternalAccountID(t *testing.T) {
	f := newWebAppSSOUserTokenRepoTestFixture(t)
	tenant, app, endUser, account := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()

	require.NoError(t, f.repo.Upsert(f.ctx, &biz.WebAppSSOUserToken{
		TenantID: tenant, AppID: app, EndUserID: endUser,
		IdPRef: "workspace", Subject: "bob@corp.com", AccountID: account,
		EncryptedRefreshToken: "cipher-internal",
	}))
	got, err := f.repo.GetByEndUser(f.ctx, tenant, app, endUser)
	require.NoError(t, err)
	require.Equal(t, account, got.AccountID)
	require.Equal(t, "workspace", got.IdPRef)
}
