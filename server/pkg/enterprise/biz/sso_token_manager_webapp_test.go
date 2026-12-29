package biz

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/auth"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
)

type fakeWebappRepo struct {
	rows map[string]*WebAppSSOUserToken
}

func newFakeWebappRepo() *fakeWebappRepo {
	return &fakeWebappRepo{rows: map[string]*WebAppSSOUserToken{}}
}

func webappKey(tenant, app, endUser string) string { return tenant + "|" + app + "|" + endUser }

func (f *fakeWebappRepo) Upsert(_ context.Context, tok *WebAppSSOUserToken) error {
	if tok.ID == "" {
		tok.ID = "row-" + webappKey(tok.TenantID, tok.AppID, tok.EndUserID)
	}
	f.rows[webappKey(tok.TenantID, tok.AppID, tok.EndUserID)] = tok
	return nil
}

func (f *fakeWebappRepo) GetByEndUser(_ context.Context, tenant, app, endUser string) (*WebAppSSOUserToken, error) {
	if row, ok := f.rows[webappKey(tenant, app, endUser)]; ok {
		return row, nil
	}
	return nil, errors2.ErrorWebAppSSOUserTokenNotFound
}

func (f *fakeWebappRepo) UpdateRefreshToken(_ context.Context, id, ciphertext string) error {
	for _, row := range f.rows {
		if row.ID == id {
			row.EncryptedRefreshToken = ciphertext
		}
	}
	return nil
}

func (f *fakeWebappRepo) DeleteByEndUser(_ context.Context, tenant, app, endUser string) error {
	delete(f.rows, webappKey(tenant, app, endUser))
	return nil
}

func webappManagerForTest(t *testing.T, repo *fakeWebappRepo, idp *fakeIdP) (SSOTokenManager, sysconf.KeyPair) {
	t.Helper()
	kp, err := sysconf.GenerateKeyPair()
	require.NoError(t, err)
	return NewSSOTokenManager(SSOTokenManagerConfig{
		WebappRepo:       repo,
		WebappIdP:        func(context.Context, string) (auth.SSOTokenClient, error) { return idp, nil },
		Cache:            auth.NewInMemorySSOTokenCache(),
		KeyPair:          func(context.Context) (sysconf.KeyPair, error) { return kp, nil },
		SkewBeforeExpiry: 1 * time.Second,
	}), kp
}

func TestManager_IssueForWebappUser_PrefersIDTokenAndCaches(t *testing.T) {
	repo := newFakeWebappRepo()
	idp := &fakeIdP{response: &auth.RefreshResponse{
		IDToken: "id.jwt", AccessToken: "access-tok",
		ExpiresAt: time.Now().Add(time.Hour), TokenType: "Bearer",
	}}
	mgr, kp := webappManagerForTest(t, repo, idp)

	cipher, err := sysconf.EncryptWithKeyPair("rt-web-1", kp)
	require.NoError(t, err)
	require.NoError(t, repo.Upsert(context.Background(), &WebAppSSOUserToken{
		TenantID: "t1", AppID: "a1", EndUserID: "e1", IdPRef: "web", EncryptedRefreshToken: cipher,
	}))

	out, err := mgr.IssueForWebappUser(context.Background(), "t1", "a1", "e1", "mcp-aud")
	require.NoError(t, err)
	require.Equal(t, "id.jwt", out.Token) // prefers id_token over access_token
	require.Equal(t, int32(1), atomic.LoadInt32(&idp.calls))

	// Second call within TTL → cache hit, no new IdP refresh.
	_, err = mgr.IssueForWebappUser(context.Background(), "t1", "a1", "e1", "mcp-aud")
	require.NoError(t, err)
	require.Equal(t, int32(1), atomic.LoadInt32(&idp.calls))
}

func TestManager_IssueForWebappUser_NoRow_ReturnsNoRefreshToken(t *testing.T) {
	repo := newFakeWebappRepo()
	idp := &fakeIdP{response: &auth.RefreshResponse{IDToken: "x", ExpiresAt: time.Now().Add(time.Hour)}}
	mgr, _ := webappManagerForTest(t, repo, idp)

	_, err := mgr.IssueForWebappUser(context.Background(), "t1", "a1", "missing", "mcp-aud")
	require.True(t, IsNoRefreshToken(err))
}
