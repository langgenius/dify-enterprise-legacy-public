package data

import (
	"context"
	"errors"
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

type ssoUserTokenRepoTestFixture struct {
	ctx  context.Context
	data *Data
	repo *ssoUserTokenRepo
}

func newSSOUserTokenRepoTestFixture(t *testing.T) *ssoUserTokenRepoTestFixture {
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

	return &ssoUserTokenRepoTestFixture{
		ctx:  context.Background(),
		data: repoData,
		repo: NewSSOUserTokenRepo(repoData, logger).(*ssoUserTokenRepo),
	}
}

func TestSSOUserTokenRepo_UpsertAndGet(t *testing.T) {
	f := newSSOUserTokenRepoTestFixture(t)
	userID := uuid.NewString()

	err := f.repo.Upsert(f.ctx, &biz.SSOUserToken{
		UserID:                userID,
		EncryptedRefreshToken: "ciphertext-v1",
	})
	require.NoError(t, err)

	got, err := f.repo.GetByUser(f.ctx, userID)
	require.NoError(t, err)
	require.Equal(t, "ciphertext-v1", got.EncryptedRefreshToken)
	require.Equal(t, userID, got.UserID)
}

func TestSSOUserTokenRepo_UpsertOverwrites(t *testing.T) {
	f := newSSOUserTokenRepoTestFixture(t)
	userID := uuid.NewString()

	require.NoError(t, f.repo.Upsert(f.ctx, &biz.SSOUserToken{
		UserID:                userID,
		EncryptedRefreshToken: "v1",
	}))
	require.NoError(t, f.repo.Upsert(f.ctx, &biz.SSOUserToken{
		UserID:                userID,
		EncryptedRefreshToken: "v2",
	}))

	got, err := f.repo.GetByUser(f.ctx, userID)
	require.NoError(t, err)
	require.Equal(t, "v2", got.EncryptedRefreshToken)
}

// T6: Upsert must preserve the existing row's PK on conflict. The manager
// captures row.ID pre-refresh and then calls UpdateRefreshToken(id, ...) to
// persist the rotated refresh_token. If Upsert rewrote the PK on every
// login (which UpdateNewValues() did before the fix), that follow-up
// UpdateRefreshToken would target a non-existent UUID and silently lose the
// rotated token — which the IdP then treats as theft on the next refresh.
func TestSSOUserTokenRepo_UpsertPreservesRowID(t *testing.T) {
	f := newSSOUserTokenRepoTestFixture(t)
	userID := uuid.NewString()

	require.NoError(t, f.repo.Upsert(f.ctx, &biz.SSOUserToken{
		UserID:                userID,
		EncryptedRefreshToken: "rt-v1",
	}))
	first, err := f.repo.GetByUser(f.ctx, userID)
	require.NoError(t, err)

	// Second Upsert (simulates next SSO login for the same user).
	require.NoError(t, f.repo.Upsert(f.ctx, &biz.SSOUserToken{
		UserID:                userID,
		EncryptedRefreshToken: "rt-v2",
	}))
	second, err := f.repo.GetByUser(f.ctx, userID)
	require.NoError(t, err)

	require.Equal(t, first.ID, second.ID,
		"Upsert on conflict must NOT rewrite the row PK; otherwise a manager-held row.ID is orphaned mid-rotation and the rotated refresh_token is lost")
	require.Equal(t, "rt-v2", second.EncryptedRefreshToken,
		"secret fields are still updated")
}

func TestSSOUserTokenRepo_UpdateRefreshToken(t *testing.T) {
	f := newSSOUserTokenRepoTestFixture(t)
	userID := uuid.NewString()

	require.NoError(t, f.repo.Upsert(f.ctx, &biz.SSOUserToken{
		UserID:                userID,
		EncryptedRefreshToken: "old",
	}))
	row, err := f.repo.GetByUser(f.ctx, userID)
	require.NoError(t, err)

	require.NoError(t, f.repo.UpdateRefreshToken(f.ctx, row.ID, "new"))

	got, err := f.repo.GetByUser(f.ctx, userID)
	require.NoError(t, err)
	require.Equal(t, "new", got.EncryptedRefreshToken)
}

func TestSSOUserTokenRepo_GetByUser_NotFound(t *testing.T) {
	f := newSSOUserTokenRepoTestFixture(t)

	_, err := f.repo.GetByUser(f.ctx, uuid.NewString())
	require.True(t, errors.Is(err, errors2.ErrorSSOUserTokenNotFound),
		"want ErrorSSOUserTokenNotFound, got %v", err)
}

func TestSSOUserTokenRepo_GetByUser_InvalidUUID(t *testing.T) {
	f := newSSOUserTokenRepoTestFixture(t)

	_, err := f.repo.GetByUser(f.ctx, "not-a-uuid")
	require.True(t, errors.Is(err, errors2.ErrorInvalidID),
		"want ErrorInvalidID, got %v", err)
}

func TestSSOUserTokenRepo_DeleteByUser(t *testing.T) {
	f := newSSOUserTokenRepoTestFixture(t)
	userID := uuid.NewString()

	require.NoError(t, f.repo.Upsert(f.ctx, &biz.SSOUserToken{
		UserID:                userID,
		EncryptedRefreshToken: "cipher",
	}))
	require.NoError(t, f.repo.DeleteByUser(f.ctx, userID))

	_, err := f.repo.GetByUser(f.ctx, userID)
	require.True(t, errors.Is(err, errors2.ErrorSSOUserTokenNotFound))
}
