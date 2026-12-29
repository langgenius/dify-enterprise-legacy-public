package biz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/auth"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
)

// fakeRepo is a thread-safe in-memory SSOUserTokenRepo for manager tests.
type fakeRepo struct {
	mu        sync.Mutex
	rows      map[string]*SSOUserToken // key = userID
	updates   int32
	getErr    error
	updateErr error
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{rows: map[string]*SSOUserToken{}}
}

func (f *fakeRepo) seed(userID, ciphertext string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := "row-" + userID
	f.rows[userID] = &SSOUserToken{
		ID: id, UserID: userID, EncryptedRefreshToken: ciphertext,
	}
	return id
}

func (f *fakeRepo) GetByUser(_ context.Context, userID string) (*SSOUserToken, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return nil, f.getErr
	}
	row, ok := f.rows[userID]
	if !ok {
		return nil, errors2.ErrorSSOUserTokenNotFound
	}
	cp := *row
	return &cp, nil
}

func (f *fakeRepo) Upsert(_ context.Context, _ *SSOUserToken) error { return nil }

func (f *fakeRepo) UpdateRefreshToken(_ context.Context, id, ciphertext string) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	atomic.AddInt32(&f.updates, 1)
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, r := range f.rows {
		if r.ID == id {
			r.EncryptedRefreshToken = ciphertext
			f.rows[k] = r
		}
	}
	return nil
}

func (f *fakeRepo) DeleteByUser(_ context.Context, _ string) error { return nil }

// fakeIdP records refresh calls and replays a canned response.
type fakeIdP struct {
	mu       sync.Mutex
	calls    int32
	delay    time.Duration
	response *auth.RefreshResponse
	err      error
	lastOpts auth.RefreshOptions
}

func (f *fakeIdP) Refresh(_ context.Context, _ string, opts auth.RefreshOptions) (*auth.RefreshResponse, error) {
	f.mu.Lock()
	f.lastOpts = opts
	f.mu.Unlock()
	atomic.AddInt32(&f.calls, 1)
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	if f.err != nil {
		return nil, f.err
	}
	cp := *f.response
	return &cp, nil
}

func managerForTest(t *testing.T, repo *fakeRepo, idp auth.SSOTokenClient) (SSOTokenManager, sysconf.KeyPair) {
	t.Helper()
	kp, err := sysconf.GenerateKeyPair()
	require.NoError(t, err)

	return NewSSOTokenManager(SSOTokenManagerConfig{
		Repo:             repo,
		IdP:              func(context.Context) (auth.SSOTokenClient, error) { return idp, nil },
		Cache:            auth.NewInMemorySSOTokenCache(),
		KeyPair:          func(context.Context) (sysconf.KeyPair, error) { return kp, nil },
		SkewBeforeExpiry: 1 * time.Second,
	}), kp
}

func TestManager_IssueForUser_RefreshesAndCaches(t *testing.T) {
	repo := newFakeRepo()
	idp := &fakeIdP{response: &auth.RefreshResponse{
		IDToken: "id-token", ExpiresAt: time.Now().Add(time.Hour), TokenType: "Bearer",
	}}
	mgr, kp := managerForTest(t, repo, idp)

	// Seed an encrypted refresh token in the repo.
	cipher, err := sysconf.EncryptWithKeyPair("rt-v1", kp)
	require.NoError(t, err)
	repo.seed("user-1", cipher)

	out1, err := mgr.IssueForUser(context.Background(), "user-1", "mcp-x")
	require.NoError(t, err)
	require.Equal(t, "id-token", out1.Token)
	require.Equal(t, "Bearer", out1.TokenType)
	require.Equal(t, int32(1), atomic.LoadInt32(&idp.calls))
	require.Equal(t, []string{"openid", "email"}, idp.lastOpts.Scopes)

	// Second call within TTL → cache hit, no new IdP call.
	out2, err := mgr.IssueForUser(context.Background(), "user-1", "mcp-x")
	require.NoError(t, err)
	require.Equal(t, "id-token", out2.Token)
	require.Equal(t, int32(1), atomic.LoadInt32(&idp.calls))
}

func TestManager_IDTokenExpiresWithItsOwnExp(t *testing.T) {
	idTokenExp := time.Now().Add(2 * time.Minute).Truncate(time.Second)
	idToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"exp": idTokenExp.Unix()}).SignedString([]byte("k"))
	require.NoError(t, err)
	repo := newFakeRepo()
	idp := &fakeIdP{response: &auth.RefreshResponse{
		IDToken: idToken, AccessToken: "access-token", ExpiresAt: time.Now().Add(85 * time.Minute),
	}}
	mgr, kp := managerForTest(t, repo, idp)
	cipher, err := sysconf.EncryptWithKeyPair("rt-v1", kp)
	require.NoError(t, err)
	repo.seed("user-1", cipher)

	out, err := mgr.IssueForUser(context.Background(), "user-1", "mcp-x")

	require.NoError(t, err)
	require.Equal(t, idToken, out.Token)
	require.True(t, out.ExpiresAt.Equal(idTokenExp), "got %s, want %s", out.ExpiresAt, idTokenExp)
}

func TestManager_DistinctAudiencesCachedSeparately(t *testing.T) {
	repo := newFakeRepo()
	idp := &fakeIdP{response: &auth.RefreshResponse{
		IDToken: "id-token", ExpiresAt: time.Now().Add(time.Hour),
	}}
	mgr, kp := managerForTest(t, repo, idp)
	cipher, _ := sysconf.EncryptWithKeyPair("rt-v1", kp)
	repo.seed("u", cipher)

	_, _ = mgr.IssueForUser(context.Background(), "u", "mcp-x")
	_, _ = mgr.IssueForUser(context.Background(), "u", "mcp-y")
	require.Equal(t, int32(2), atomic.LoadInt32(&idp.calls))
}

func TestManager_PersistsRotatedRefreshToken(t *testing.T) {
	repo := newFakeRepo()
	idp := &fakeIdP{response: &auth.RefreshResponse{
		IDToken: "id-token", RefreshToken: "rt-v2",
		ExpiresAt: time.Now().Add(time.Hour),
	}}
	mgr, kp := managerForTest(t, repo, idp)
	cipher, _ := sysconf.EncryptWithKeyPair("rt-v1", kp)
	rowID := repo.seed("user-1", cipher)

	_, err := mgr.IssueForUser(context.Background(), "user-1", "mcp-x")
	require.NoError(t, err)
	require.Equal(t, int32(1), atomic.LoadInt32(&repo.updates))

	// Verify the stored ciphertext decrypts back to the rotated token.
	got := repo.rows["user-1"]
	require.Equal(t, rowID, got.ID)
	plain, err := sysconf.DecryptWithKeyPair(got.EncryptedRefreshToken, kp)
	require.NoError(t, err)
	require.Equal(t, "rt-v2", plain)
}

func TestManager_DoesNotPersistUnrotatedRefreshToken(t *testing.T) {
	repo := newFakeRepo()
	idp := &fakeIdP{response: &auth.RefreshResponse{
		IDToken: "id-token", RefreshToken: "rt-v1", // same as stored
		ExpiresAt: time.Now().Add(time.Hour),
	}}
	mgr, kp := managerForTest(t, repo, idp)
	cipher, _ := sysconf.EncryptWithKeyPair("rt-v1", kp)
	repo.seed("user-1", cipher)

	_, err := mgr.IssueForUser(context.Background(), "user-1", "mcp-x")
	require.NoError(t, err)
	require.Equal(t, int32(0), atomic.LoadInt32(&repo.updates),
		"unrotated token should not trigger an update")
}

func TestManager_SingleFlight(t *testing.T) {
	repo := newFakeRepo()
	idp := &fakeIdP{
		response: &auth.RefreshResponse{IDToken: "id-token", ExpiresAt: time.Now().Add(time.Hour)},
		delay:    80 * time.Millisecond,
	}
	mgr, kp := managerForTest(t, repo, idp)
	cipher, _ := sysconf.EncryptWithKeyPair("rt-v1", kp)
	repo.seed("u", cipher)

	const n = 12
	var wg sync.WaitGroup
	wg.Add(n)
	for range n {
		go func() {
			defer wg.Done()
			_, _ = mgr.IssueForUser(context.Background(), "u", "mcp-x")
		}()
	}
	wg.Wait()
	require.Equal(t, int32(1), atomic.LoadInt32(&idp.calls),
		"single-flight must coalesce concurrent calls for the same (user, audience)")
}

func TestManager_NoRefreshToken(t *testing.T) {
	repo := newFakeRepo()
	idp := &fakeIdP{}
	mgr, _ := managerForTest(t, repo, idp)

	_, err := mgr.IssueForUser(context.Background(), "ghost", "mcp-x")
	require.Error(t, err)
	require.True(t, IsNoRefreshToken(err), "want IsNoRefreshToken, got %v", err)
	require.False(t, IsRefreshFailed(err))
}

func TestManager_RefreshFailed_InvalidGrant(t *testing.T) {
	repo := newFakeRepo()
	idp := &fakeIdP{err: &fakeOIDCErr{code: "invalid_grant", desc: "revoked"}}
	mgr, kp := managerForTest(t, repo, idp)
	cipher, _ := sysconf.EncryptWithKeyPair("rt", kp)
	repo.seed("u", cipher)

	_, err := mgr.IssueForUser(context.Background(), "u", "mcp-x")
	require.Error(t, err)
	require.True(t, IsRefreshFailed(err), "want IsRefreshFailed, got %v", err)
}

// fakeOIDCErr satisfies the same shape auth.IsInvalidGrant looks for via type
// assertion. The exported oidcErr type lives in pkg/auth; we mirror the JSON
// fields here.
type fakeOIDCErr struct {
	code string
	desc string
}

func (e *fakeOIDCErr) Error() string { return e.code + ": " + e.desc }

func TestManager_OAuth2_FallbackToAccessTokenWhenIDTokenEmpty(t *testing.T) {
	// OAuth2 IdPs typically don't return id_token. The manager must forward
	// the access_token instead so OAuth2-SSO workspaces can use this feature.
	repo := newFakeRepo()
	idp := &fakeIdP{response: &auth.RefreshResponse{
		IDToken:     "", // OAuth2 → no id_token
		AccessToken: "oauth2-access-token",
		ExpiresAt:   time.Now().Add(time.Hour),
		TokenType:   "Bearer",
	}}
	mgr, kp := managerForTest(t, repo, idp)
	cipher, _ := sysconf.EncryptWithKeyPair("rt-v1", kp)
	repo.seed("u", cipher)

	out, err := mgr.IssueForUser(context.Background(), "u", "mcp-x")
	require.NoError(t, err)
	require.Equal(t, "oauth2-access-token", out.Token,
		"OAuth2 path should forward access_token when id_token is empty")
	require.Equal(t, "Bearer", out.TokenType)
}

// Resolver surfaces ErrSSODisabled when live SSO settings aren't refresh-
// capable (SAML, unset protocol, or unreadable config). The manager must
// pass that through as IsSSODisabled — wrapping it under ErrRefreshFailed
// would tell the end-user to re-SSO, when the actual remedy is for an
// admin to configure SSO in the UI.
func TestManager_IdPResolverSSODisabled_SurfacesAsSSODisabled(t *testing.T) {
	repo := newFakeRepo()
	kp, err := sysconf.GenerateKeyPair()
	require.NoError(t, err)
	cipher, err := sysconf.EncryptWithKeyPair("rt-v1", kp)
	require.NoError(t, err)
	repo.seed("user-1", cipher)

	mgr := NewSSOTokenManager(SSOTokenManagerConfig{
		Repo: repo,
		IdP: func(context.Context) (auth.SSOTokenClient, error) {
			return nil, ErrSSODisabled
		},
		Cache:            auth.NewInMemorySSOTokenCache(),
		KeyPair:          func(context.Context) (sysconf.KeyPair, error) { return kp, nil },
		SkewBeforeExpiry: 1 * time.Second,
	})

	_, err = mgr.IssueForUser(context.Background(), "user-1", "mcp-x")
	require.Error(t, err)
	require.True(t, IsSSODisabled(err), "want IsSSODisabled, got %v", err)
	require.False(t, IsRefreshFailed(err), "ErrSSODisabled must not also be IsRefreshFailed; the remedies differ")
}

// Resolver is invoked on every refresh — not just at construction — so live
// admin-UI changes to the workspace SSO settings take effect without a
// restart. This pins the contract that the manager doesn't cache the IdP
// client across calls.
func TestManager_IdPResolverInvokedPerRefresh(t *testing.T) {
	repo := newFakeRepo()
	kp, err := sysconf.GenerateKeyPair()
	require.NoError(t, err)
	cipher, err := sysconf.EncryptWithKeyPair("rt-v1", kp)
	require.NoError(t, err)
	repo.seed("user-1", cipher)

	var resolveCalls int32
	idp := &fakeIdP{response: &auth.RefreshResponse{
		IDToken: "id-token", ExpiresAt: time.Now().Add(time.Hour),
	}}

	mgr := NewSSOTokenManager(SSOTokenManagerConfig{
		Repo: repo,
		IdP: func(context.Context) (auth.SSOTokenClient, error) {
			atomic.AddInt32(&resolveCalls, 1)
			return idp, nil
		},
		Cache:   auth.NewInMemorySSOTokenCache(),
		KeyPair: func(context.Context) (sysconf.KeyPair, error) { return kp, nil },
		// Set skew so the cached token is treated as expired immediately,
		// forcing a re-refresh and a second resolver call.
		SkewBeforeExpiry: 2 * time.Hour,
	})

	_, err = mgr.IssueForUser(context.Background(), "user-1", "mcp-x")
	require.NoError(t, err)
	_, err = mgr.IssueForUser(context.Background(), "user-1", "mcp-x")
	require.NoError(t, err)

	require.Equal(t, int32(2), atomic.LoadInt32(&resolveCalls),
		"resolver must be called on each refresh so live SSO config changes are picked up")
}

// Simulates an admin editing the workspace SSO settings between two MCP
// requests (e.g. rotating the IdP client credentials, or migrating from one
// OIDC IdP to another). The first IssueForUser hits IdP A; after the
// "settings change" the resolver starts returning IdP B; the next call must
// hit IdP B with no restart. Pins that the manager doesn't snapshot the
// client at construction time.
func TestManager_DynamicSSOConfigChange_PicksUpNewIdPWithoutRestart(t *testing.T) {
	repo := newFakeRepo()
	kp, err := sysconf.GenerateKeyPair()
	require.NoError(t, err)
	cipher, err := sysconf.EncryptWithKeyPair("rt-v1", kp)
	require.NoError(t, err)
	repo.seed("user-1", cipher)

	idpA := &fakeIdP{response: &auth.RefreshResponse{
		IDToken: "from-idp-A", ExpiresAt: time.Now().Add(time.Hour),
	}}
	idpB := &fakeIdP{response: &auth.RefreshResponse{
		IDToken: "from-idp-B", ExpiresAt: time.Now().Add(time.Hour),
	}}

	// The "current settings" — what the admin most recently saved.
	var mu sync.Mutex
	current := auth.SSOTokenClient(idpA)
	setCurrent := func(c auth.SSOTokenClient) {
		mu.Lock()
		defer mu.Unlock()
		current = c
	}

	mgr := NewSSOTokenManager(SSOTokenManagerConfig{
		Repo: repo,
		IdP: func(context.Context) (auth.SSOTokenClient, error) {
			mu.Lock()
			defer mu.Unlock()
			return current, nil
		},
		Cache:   auth.NewInMemorySSOTokenCache(),
		KeyPair: func(context.Context) (sysconf.KeyPair, error) { return kp, nil },
		// Aggressive skew so the cache doesn't shortcut the second call.
		SkewBeforeExpiry: 2 * time.Hour,
	})

	// First call: admin's saved config points to IdP A.
	out, err := mgr.IssueForUser(context.Background(), "user-1", "mcp-x")
	require.NoError(t, err)
	require.Equal(t, "from-idp-A", out.Token, "before settings change, manager must hit IdP A")
	require.Equal(t, int32(1), atomic.LoadInt32(&idpA.calls))
	require.Equal(t, int32(0), atomic.LoadInt32(&idpB.calls))

	// Admin opens the SSO settings page and rotates client credentials /
	// switches the configured IdP. sysconf would now return a different
	// auth.SSOTokenClientConfig; mirror that here by swapping what the
	// resolver returns.
	setCurrent(idpB)

	// Second call: manager must re-resolve and hit IdP B. If it had
	// snapshotted IdP A at construction time, this would still hit A and
	// the assertion below would fail.
	out, err = mgr.IssueForUser(context.Background(), "user-1", "mcp-x")
	require.NoError(t, err)
	require.Equal(t, "from-idp-B", out.Token,
		"after settings change, manager must hit IdP B without a restart")
	require.Equal(t, int32(1), atomic.LoadInt32(&idpA.calls), "IdP A must not be called again")
	require.Equal(t, int32(1), atomic.LoadInt32(&idpB.calls), "IdP B must serve the post-rotation call")
}

func TestManager_RepoUnexpectedError(t *testing.T) {
	repo := newFakeRepo()
	repo.getErr = errors.New("database down")
	mgr, _ := managerForTest(t, repo, &fakeIdP{})

	_, err := mgr.IssueForUser(context.Background(), "u", "mcp-x")
	require.Error(t, err)
	require.False(t, IsNoRefreshToken(err), "DB error is not a 'no refresh token' case")
	require.False(t, IsRefreshFailed(err), "DB error is not a 'refresh failed' case")
}

// T1: real auth.IsInvalidGrant path propagates through the manager.
// Uses a real httptest IdP returning RFC 6749 {"error":"invalid_grant"} so
// the test exercises the SSOTokenClient → manager wrap end-to-end. The
// fakeIdP tests above can't catch this because they bypass auth.oidcErr
// parsing entirely.
func TestManager_RealInvalidGrantPropagatesThroughManager(t *testing.T) {
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"refresh_token revoked"}`))
	}))
	t.Cleanup(idp.Close)

	repo := newFakeRepo()
	mgr, kp := managerForTest(t, repo, nil) // we'll swap the IdP for a real client below
	// Swap the fake IdP for a real SSOTokenClient pointed at the stub IdP.
	realClient := auth.NewSSOTokenClient(auth.SSOTokenClientConfig{
		TokenEndpoint: idp.URL,
		ClientID:      "dify-enterprise",
		ClientSecret:  "secret",
	})
	mgr.(*ssoTokenManager).cfg.IdP = func(context.Context) (auth.SSOTokenClient, error) { return realClient, nil }

	encryptedRT, err := sysconf.EncryptWithKeyPair("rt-v1", kp)
	require.NoError(t, err)
	repo.seed("user-1", encryptedRT)

	_, err = mgr.IssueForUser(context.Background(), "user-1", "mcp-x")
	require.Error(t, err)
	require.True(t, IsRefreshFailed(err), "IsRefreshFailed must match the wrapped sentinel")
	require.True(t, auth.IsInvalidGrant(err),
		"auth.IsInvalidGrant must match the preserved oidcErr chain (fmt.Errorf %%w: %%w wraps both)")
}

// T2: when UpdateRefreshToken fails after a rotation, the issued token is
// still returned (the IdP refresh did succeed) but the failure surfaces in
// the logger so operators see the problem before it converts into IdP-side
// "theft detected" revocation on the next call.
func TestManager_RotatedRefreshTokenPersistFailureIsLogged(t *testing.T) {
	repo := newFakeRepo()
	repo.updateErr = errors.New("postgres write timeout")

	idp := &fakeIdP{response: &auth.RefreshResponse{
		IDToken:      "fresh-id-token",
		AccessToken:  "fresh-access",
		RefreshToken: "rt-v2-ROTATED", // different from the seeded "rt-v1" → triggers UpdateRefreshToken
		TokenType:    "Bearer",
		ExpiresAt:    time.Now().Add(time.Hour),
	}}

	mgr, kp := managerForTest(t, repo, idp)

	// Capture logs so we can assert the Warn fired.
	var buf bytes.Buffer
	mgr.(*ssoTokenManager).cfg.Logger = slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))

	encryptedRT, err := sysconf.EncryptWithKeyPair("rt-v1", kp)
	require.NoError(t, err)
	repo.seed("user-1", encryptedRT)

	tok, err := mgr.IssueForUser(context.Background(), "user-1", "mcp-x")
	require.NoError(t, err, "rotation-persist failure must not propagate to the caller")
	require.Equal(t, "fresh-id-token", tok.Token,
		"caller gets the issued token even when persistence of the rotated refresh_token failed")

	var entry map[string]any
	require.NoError(t, json.NewDecoder(&buf).Decode(&entry),
		"a Warn log entry MUST be emitted so operators see the failed rotation")
	require.Equal(t, "WARN", entry["level"])
	require.Contains(t, entry["msg"], "failed to persist rotated refresh_token")
}
