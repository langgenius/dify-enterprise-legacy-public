package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/enterprise/middleware"
	"github.com/langgenius/dify-enterprise/pkg/oauthtoken"
)

const testSecret = "test-inner-secret"

// stubRepo + stubCache satisfy oauthtoken.Repo / AuthInnerCache for handler
// tests. Handler-level Task 4 tests don't exercise resolve, but the stubs are
// shaped for Task 5 so they don't need rewriting.
type stubRepo struct {
	row    *oauthtoken.AccessToken
	flip   bool
	flipFn func()
}

func (s *stubRepo) FindByTokenHash(_ context.Context, _ string) (*oauthtoken.AccessToken, error) {
	return s.row, nil
}
func (s *stubRepo) HardExpire(_ context.Context, _ uuid.UUID) (bool, error) {
	if s.flipFn != nil {
		s.flipFn()
	}
	return s.flip, nil
}

type stubCache struct {
	store map[string][]byte
	neg   map[string]bool
}

func newStubCache() *stubCache {
	return &stubCache{store: map[string][]byte{}, neg: map[string]bool{}}
}
func (s *stubCache) Get(_ context.Context, h string) (*oauthtoken.AccessToken, bool, error) {
	if s.neg[h] {
		return nil, true, nil
	}
	if raw, ok := s.store[h]; ok {
		var r oauthtoken.AccessToken
		_ = json.Unmarshal(raw, &r)
		return &r, true, nil
	}
	return nil, false, nil
}
func (s *stubCache) SetPositive(_ context.Context, h string, r *oauthtoken.AccessToken) error {
	body, _ := json.Marshal(r)
	s.store[h] = body
	return nil
}
func (s *stubCache) SetNegative(_ context.Context, h string) error { s.neg[h] = true; return nil }
func (s *stubCache) Invalidate(_ context.Context, h string) error {
	delete(s.store, h)
	delete(s.neg, h)
	return nil
}

// newAuthInner constructs the service directly via its struct literal —
// avoids a hard dep on the full conf.Server shape. NewAuthInnerService
// itself is exercised indirectly through anyone wiring it via conf.
func newAuthInner(t *testing.T, repo *stubRepo, cache *stubCache) http.Handler {
	t.Helper()
	svc := &AuthInnerService{
		repo:           repo,
		cache:          cache,
		innerSecretKey: testSecret,
		logger:         slog.New(slog.NewJSONHandler(io.Discard, nil)),
	}
	return svc.HTTPHandler()
}

func postJSON(t *testing.T, h http.Handler, secret string, body any) *httptest.ResponseRecorder {
	t.Helper()
	bs, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/inner/api/auth/check-access-oauth", bytes.NewReader(bs))
	if secret != "" {
		req.Header.Set(middleware.EnterpriseSecretKeyHeader, secret)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAuthInner_RejectsNonPost(t *testing.T) {
	h := newAuthInner(t, &stubRepo{}, newStubCache())
	req := httptest.NewRequest(http.MethodGet, "/inner/api/auth/check-access-oauth", nil)
	req.Header.Set(middleware.EnterpriseSecretKeyHeader, testSecret)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status: got %d want 405", rec.Code)
	}
}

func TestAuthInner_RejectsMissingSecret(t *testing.T) {
	h := newAuthInner(t, &stubRepo{}, newStubCache())
	rec := postJSON(t, h, "", map[string]string{"token": "dfoa_x"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status: got %d want 401", rec.Code)
	}
}

func TestAuthInner_RejectsWrongSecret(t *testing.T) {
	h := newAuthInner(t, &stubRepo{}, newStubCache())
	rec := postJSON(t, h, "wrong", map[string]string{"token": "dfoa_x"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status: got %d want 401", rec.Code)
	}
}

func TestAuthInner_RejectsEmptyToken(t *testing.T) {
	h := newAuthInner(t, &stubRepo{}, newStubCache())
	rec := postJSON(t, h, testSecret, map[string]string{"token": ""})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status: got %d want 400", rec.Code)
	}
}

func TestAuthInner_RejectsUnknownPrefix(t *testing.T) {
	h := newAuthInner(t, &stubRepo{}, newStubCache())
	rec := postJSON(t, h, testSecret, map[string]string{"token": "garbage_token"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status: got %d want 401", rec.Code)
	}
}

func TestAuthInner_AccountVariant_HappyResolve(t *testing.T) {
	acc := uuid.New()
	id := uuid.New()
	repo := &stubRepo{row: &oauthtoken.AccessToken{
		ID: id, SubjectEmail: "alice@example.com",
		AccountID: &acc, Prefix: "dfoa_",
		ExpiresAt: time.Now().Add(time.Hour),
	}}
	h := newAuthInner(t, repo, newStubCache())

	rec := postJSON(t, h, testSecret, map[string]string{"token": "dfoa_alicetoken"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want 200; body=%s", rec.Code, rec.Body.String())
	}
	var got AuthInnerReply
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.SubjectType != "account" {
		t.Errorf("SubjectType: got %q want account", got.SubjectType)
	}
	if got.SubjectEmail != "alice@example.com" {
		t.Errorf("SubjectEmail: got %q", got.SubjectEmail)
	}
	if got.AccountID != acc.String() {
		t.Errorf("AccountID: got %q want %q", got.AccountID, acc.String())
	}
	if got.TokenID != id.String() {
		t.Errorf("TokenID: got %q want %q", got.TokenID, id.String())
	}
	if got.Source != "openapi-bearer" {
		t.Errorf("Source: got %q want openapi-bearer", got.Source)
	}
}

func TestAuthInner_AccountVariant_CachePopulatedAfterMiss(t *testing.T) {
	acc := uuid.New()
	repo := &stubRepo{row: &oauthtoken.AccessToken{
		ID: uuid.New(), SubjectEmail: "alice@example.com",
		AccountID: &acc, Prefix: "dfoa_", ExpiresAt: time.Now().Add(time.Hour),
	}}
	cache := newStubCache()
	h := newAuthInner(t, repo, cache)

	rec := postJSON(t, h, testSecret, map[string]string{"token": "dfoa_alicetoken"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status: %d", rec.Code)
	}
	if len(cache.store) != 1 {
		t.Errorf("expected 1 positive cache entry, got %d", len(cache.store))
	}
	if len(cache.neg) != 0 {
		t.Errorf("expected no negative entries, got %d", len(cache.neg))
	}
}

func TestAuthInner_UnknownToken_NegativeCached(t *testing.T) {
	repo := &stubRepo{row: nil}
	cache := newStubCache()
	h := newAuthInner(t, repo, cache)

	rec := postJSON(t, h, testSecret, map[string]string{"token": "dfoa_unknown"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status: got %d want 401", rec.Code)
	}
	if len(cache.neg) != 1 {
		t.Errorf("expected 1 negative entry, got %d", len(cache.neg))
	}
}

func TestAuthInner_CacheHitSkipsRepo(t *testing.T) {
	acc := uuid.New()
	repo := &stubRepo{row: nil} // would refuse if asked
	cache := newStubCache()
	row := &oauthtoken.AccessToken{
		ID: uuid.New(), SubjectEmail: "alice@example.com",
		AccountID: &acc, Prefix: "dfoa_", ExpiresAt: time.Now().Add(time.Hour),
	}
	if err := cache.SetPositive(context.Background(), oauthtoken.SHA256Hex("dfoa_alicetoken"), row); err != nil {
		t.Fatalf("seed cache: %v", err)
	}
	h := newAuthInner(t, repo, cache)

	rec := postJSON(t, h, testSecret, map[string]string{"token": "dfoa_alicetoken"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want 200; body=%s", rec.Code, rec.Body.String())
	}
}

func TestAuthInner_HardExpiresWhenExpiresAtPast(t *testing.T) {
	id := uuid.New()
	acc := uuid.New()
	flips := 0
	repo := &stubRepo{
		row: &oauthtoken.AccessToken{
			ID: id, SubjectEmail: "alice@example.com",
			AccountID: &acc, Prefix: "dfoa_",
			ExpiresAt: time.Now().Add(-time.Second),
		},
		flip:   true,
		flipFn: func() { flips++ },
	}
	cache := newStubCache()
	h := newAuthInner(t, repo, cache)

	rec := postJSON(t, h, testSecret, map[string]string{"token": "dfoa_expired"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status: got %d want 401", rec.Code)
	}
	if flips != 1 {
		t.Errorf("HardExpire calls: got %d want 1", flips)
	}
	if len(cache.neg) != 1 {
		t.Errorf("expected 1 negative cache entry, got %d", len(cache.neg))
	}
}

func TestAuthInner_HardExpireIdempotentSecondCall(t *testing.T) {
	id := uuid.New()
	acc := uuid.New()
	flips := 0
	repo := &stubRepo{
		row: &oauthtoken.AccessToken{
			ID: id, SubjectEmail: "alice@example.com",
			AccountID: &acc, Prefix: "dfoa_",
			ExpiresAt: time.Now().Add(-time.Second),
		},
		flip:   false, // simulate parallel worker already flipped
		flipFn: func() { flips++ },
	}
	cache := newStubCache()
	h := newAuthInner(t, repo, cache)

	rec := postJSON(t, h, testSecret, map[string]string{"token": "dfoa_expired"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status: got %d want 401", rec.Code)
	}
	// Handler must always call HardExpire when expired; the CAS itself
	// is the idempotency primitive (returns flipped=false on second call).
	if flips != 1 {
		t.Errorf("HardExpire calls: got %d want 1", flips)
	}
}

func TestAuthInner_VariantMismatch_dfoaWithoutAccountID(t *testing.T) {
	repo := &stubRepo{row: &oauthtoken.AccessToken{
		ID: uuid.New(), SubjectEmail: "ghost@example.com",
		AccountID: nil, Prefix: "dfoa_",
		ExpiresAt: time.Now().Add(time.Hour),
	}}
	h := newAuthInner(t, repo, newStubCache())
	rec := postJSON(t, h, testSecret, map[string]string{"token": "dfoa_ghost"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status: got %d want 401", rec.Code)
	}
}

func TestAuthInner_VariantMismatch_dfoeWithAccountID(t *testing.T) {
	acc := uuid.New()
	repo := &stubRepo{row: &oauthtoken.AccessToken{
		ID: uuid.New(), SubjectEmail: "x@example.com",
		AccountID: &acc, Prefix: "dfoe_",
		ExpiresAt: time.Now().Add(time.Hour),
	}}
	h := newAuthInner(t, repo, newStubCache())
	rec := postJSON(t, h, testSecret, map[string]string{"token": "dfoe_x"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status: got %d want 401", rec.Code)
	}
}

func TestAuthInner_AuditEmitOnHardExpire(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))

	id := uuid.New()
	acc := uuid.New()
	repo := &stubRepo{
		row: &oauthtoken.AccessToken{
			ID: id, SubjectEmail: "alice@example.com",
			AccountID: &acc, Prefix: "dfoa_",
			ExpiresAt: time.Now().Add(-time.Second),
		},
		flip: true,
	}
	svc := &AuthInnerService{repo: repo, cache: newStubCache(), innerSecretKey: testSecret, logger: logger}
	rec := postJSON(t, svc.HTTPHandler(), testSecret, map[string]string{"token": "dfoa_expired"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status: %d", rec.Code)
	}

	logged := buf.String()
	_ = io.Discard
	if !bytes.Contains([]byte(logged), []byte("oauth.token_expired")) {
		t.Errorf("audit log missing oauth.token_expired event; got: %s", logged)
	}
	if !bytes.Contains([]byte(logged), []byte(id.String())) {
		t.Errorf("audit log missing token id %s; got: %s", id, logged)
	}
}
