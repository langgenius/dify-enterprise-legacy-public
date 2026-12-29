package service

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/middleware"
	"github.com/langgenius/dify-enterprise/pkg/oauthtoken"
)

const (
	prefixAccount     = "dfoa_"
	prefixExternalSSO = "dfoe_"
)

const sourceOpenapiBearer = "openapi-bearer"

const auditOAuthExpired = "oauth.token_expired"

// AuthInnerCache is the narrow cache surface AuthInnerService needs. Declared
// locally so tests can stub it without spinning Redis. *oauthtoken.Cache
// satisfies it implicitly; the wire binding lands in Task 7.
type AuthInnerCache interface {
	Get(ctx context.Context, tokenHash string) (*oauthtoken.AccessToken, bool, error)
	SetPositive(ctx context.Context, tokenHash string, row *oauthtoken.AccessToken) error
	SetNegative(ctx context.Context, tokenHash string) error
	Invalidate(ctx context.Context, tokenHash string) error
}

type AuthInnerService struct {
	repo           oauthtoken.Repo
	cache          AuthInnerCache
	innerSecretKey string
	logger         *slog.Logger
}

func NewAuthInnerService(c *conf.Server, repo oauthtoken.Repo, cache AuthInnerCache) *AuthInnerService {
	return &AuthInnerService{
		repo:           repo,
		cache:          cache,
		innerSecretKey: c.Enterprise.ApiSecretKey,
		logger:         slog.Default(),
	}
}

type AuthInnerRequest struct {
	Token string `json:"token"`
}

// AuthInnerReply mirrors the subset of api/libs/oauth_bearer.py::AuthContext
// that the gateway dify_rbac module needs. SubjectType is "account" or
// "external_sso".
type AuthInnerReply struct {
	SubjectType   string `json:"subject_type"`
	SubjectEmail  string `json:"subject_email"`
	SubjectIssuer string `json:"subject_issuer,omitempty"`
	AccountID     string `json:"account_id,omitempty"`
	TokenID       string `json:"token_id"`
	Source        string `json:"source"`
}

func (s *AuthInnerService) HTTPHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if !s.checkSecret(r) {
			writeJSONError(w, http.StatusUnauthorized, "invalid inner api key")
			return
		}
		var req AuthInnerRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		token := strings.TrimSpace(req.Token)
		if token == "" {
			writeJSONError(w, http.StatusBadRequest, "token required")
			return
		}
		if !isKnownPrefix(token) {
			writeJSONError(w, http.StatusUnauthorized, "unknown token prefix")
			return
		}
		s.resolve(w, r.Context(), token)
	})
}

func (s *AuthInnerService) resolve(w http.ResponseWriter, ctx context.Context, token string) {
	hash := oauthtoken.SHA256Hex(token)

	cached, hit, err := s.cache.Get(ctx, hash)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "cache unavailable")
		return
	}
	if hit && cached == nil {
		writeJSONError(w, http.StatusUnauthorized, "token unknown or revoked")
		return
	}
	if hit && cached != nil {
		// Cache payload omits Prefix; variant check on cache-hit path uses
		// AccountID only. Prefix invariant was enforced when this row was
		// admitted to the cache by the DB-read path below.
		if !s.matchesVariantCache(token, cached) {
			writeJSONError(w, http.StatusUnauthorized, "token variant mismatch")
			return
		}
		s.replyForRow(w, token, cached)
		return
	}

	row, err := s.repo.FindByTokenHash(ctx, hash)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "store unavailable")
		return
	}
	if row == nil {
		_ = s.cache.SetNegative(ctx, hash)
		writeJSONError(w, http.StatusUnauthorized, "token unknown or revoked")
		return
	}

	now := time.Now()
	if !row.ExpiresAt.After(now) {
		flipped, _ := s.repo.HardExpire(ctx, row.ID)
		_ = s.cache.Invalidate(ctx, hash)
		_ = s.cache.SetNegative(ctx, hash)
		if flipped {
			s.logger.Info("audit",
				slog.String("event", auditOAuthExpired),
				slog.String("token_id", row.ID.String()),
				slog.Bool("audit", true),
			)
		}
		writeJSONError(w, http.StatusUnauthorized, "token_expired")
		return
	}

	if !s.matchesVariantModel(token, row) {
		s.logger.Error("internal_state_invariant: oauth token variant mismatch",
			slog.String("token_id", row.ID.String()),
			slog.String("prefix", row.Prefix),
			slog.Bool("has_account_id", row.AccountID != nil),
		)
		writeJSONError(w, http.StatusUnauthorized, "token variant mismatch")
		return
	}

	_ = s.cache.SetPositive(ctx, hash, row)
	s.replyForRow(w, token, row)
}

// matchesVariantModel checks BOTH prefix and AccountID null-ness — used on
// fresh DB reads. dfoa_ ⇔ AccountID != nil ∧ row.Prefix == "dfoa_";
// dfoe_ ⇔ AccountID == nil ∧ row.Prefix == "dfoe_".
func (s *AuthInnerService) matchesVariantModel(token string, row *oauthtoken.AccessToken) bool {
	if strings.HasPrefix(token, prefixAccount) {
		return row.AccountID != nil && row.Prefix == prefixAccount
	}
	return row.AccountID == nil && row.Prefix == prefixExternalSSO
}

// matchesVariantCache checks only AccountID null-ness — cache payload omits
// Prefix. Safe because matchesVariantModel ran on the DB-read path.
func (s *AuthInnerService) matchesVariantCache(token string, row *oauthtoken.AccessToken) bool {
	if strings.HasPrefix(token, prefixAccount) {
		return row.AccountID != nil
	}
	return row.AccountID == nil
}

func (s *AuthInnerService) replyForRow(w http.ResponseWriter, token string, row *oauthtoken.AccessToken) {
	subjectType := "account"
	if !strings.HasPrefix(token, prefixAccount) {
		subjectType = "external_sso"
	}
	reply := AuthInnerReply{
		SubjectType:   subjectType,
		SubjectEmail:  row.SubjectEmail,
		SubjectIssuer: row.SubjectIssuer,
		TokenID:       row.ID.String(),
		Source:        sourceOpenapiBearer,
	}
	if row.AccountID != nil {
		reply.AccountID = row.AccountID.String()
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(reply)
}

func (s *AuthInnerService) checkSecret(r *http.Request) bool {
	if strings.TrimSpace(s.innerSecretKey) == "" {
		return false
	}
	got := r.Header.Get(middleware.EnterpriseSecretKeyHeader)
	if got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.innerSecretKey)) == 1
}

func isKnownPrefix(token string) bool {
	return strings.HasPrefix(token, prefixAccount) || strings.HasPrefix(token, prefixExternalSSO)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
