package controltoken

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/util/jws"
)

const testKey = "controltoken-test-key"

func newSignerVerifier(key SigningKey) (*Signer, *Verifier) {
	ks := NewKeySet(key)
	return NewSigner(ks), NewVerifier(ks)
}

func TestSignVerifyRoundTrip(t *testing.T) {
	signer, verifier := newSignerVerifier(testKey)
	envID := uuid.New()
	tests := []struct {
		name  string
		scope RunnerScope
	}{
		{
			name: "shared runner",
			scope: RunnerScope{
				EnvironmentID: envID,
				RunnerID:      uuid.New(),
			},
		},
		{
			name: "isolated runner",
			scope: RunnerScope{
				TenantID:      uuid.New(),
				EnvironmentID: envID,
				RunnerID:      uuid.New(),
				DeploymentID:  uuid.New(),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token, expiresAt, err := signer.IssueControlToken(tt.scope)
			if err != nil {
				t.Fatalf("IssueControlToken: %v", err)
			}
			if token == "" || expiresAt.IsZero() {
				t.Fatal("expected a signed token with an expiry")
			}

			scope, err := verifier.Verify(token)
			if err != nil {
				t.Fatalf("Verify: %v", err)
			}
			if *scope != tt.scope {
				t.Fatalf("scope = %+v, want %+v", scope, tt.scope)
			}
		})
	}
}

func TestControlTokenUsesControlAudience(t *testing.T) {
	signer, _ := newSignerVerifier(testKey)
	token, _, err := signer.IssueControlToken(RunnerScope{
		EnvironmentID: uuid.New(),
		RunnerID:      uuid.New(),
	})
	if err != nil {
		t.Fatalf("IssueControlToken: %v", err)
	}
	keySet, err := jws.NewKeySetFromSharedSecret(testKey)
	if err != nil {
		t.Fatalf("NewKeySetFromSharedSecret: %v", err)
	}
	var claims Claims
	if err := jws.Verify(keySet, token, jws.AudAppRunnerControlToken, &claims); err != nil {
		t.Fatalf("verify control audience: %v", err)
	}
	if err := jws.Verify(keySet, token, jws.AudStateEnvelope, &claims); err == nil {
		t.Fatal("control token must not verify under another audience")
	}
}

func TestIssueControlTokenRejectsInvalidScope(t *testing.T) {
	signer, _ := newSignerVerifier(testKey)
	tests := []struct {
		name  string
		scope RunnerScope
	}{
		{
			name: "partial isolated scope",
			scope: RunnerScope{
				TenantID:      uuid.New(),
				EnvironmentID: uuid.New(),
				RunnerID:      uuid.New(),
			},
		},
		{
			name:  "missing environment",
			scope: RunnerScope{RunnerID: uuid.New()},
		},
		{
			name:  "missing runner",
			scope: RunnerScope{EnvironmentID: uuid.New()},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := signer.IssueControlToken(tt.scope)
			if !errors.Is(err, ErrInvalidControlTokenScope) {
				t.Fatalf("IssueControlToken: got %v, want ErrInvalidControlTokenScope", err)
			}
		})
	}
}

// The isolated claims are all-or-none. A token carrying only some of them must
// be rejected outright: treating it as a shared token would silently widen a
// single-deployment runner to the whole environment.
func TestVerifyRejectsPartialIsolatedClaims(t *testing.T) {
	cases := []struct {
		name       string
		tenant     bool
		deployment bool
	}{
		{name: "tenant only", tenant: true},
		{name: "deployment only", deployment: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			claims := Claims{EnvironmentID: uuid.NewString()}
			if tc.tenant {
				claims.TenantID = uuid.NewString()
			}
			if tc.deployment {
				claims.DeploymentID = uuid.NewString()
			}
			requireVerifyRejectsScope(t, claims)
		})
	}
}

func TestVerifyRejectsMalformedScopeClaims(t *testing.T) {
	cases := []struct {
		name   string
		claims Claims
	}{
		{name: "missing environment id", claims: Claims{}},
		{name: "malformed environment id", claims: Claims{EnvironmentID: "not-a-uuid"}},
		{name: "malformed runner id", claims: Claims{EnvironmentID: uuid.NewString(), RunnerID: "not-a-uuid"}},
		{
			name: "whitespace tenant id",
			claims: Claims{
				TenantID:      " ",
				EnvironmentID: uuid.NewString(),
				DeploymentID:  uuid.NewString(),
			},
		},
		{
			name: "malformed deployment id",
			claims: Claims{
				TenantID:      uuid.NewString(),
				EnvironmentID: uuid.NewString(),
				DeploymentID:  "not-a-uuid",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireVerifyRejectsScope(t, tc.claims)
		})
	}
}

func requireVerifyRejectsScope(t *testing.T, claims Claims) {
	t.Helper()

	claims.Issuer = issuer
	if claims.RunnerID == "" {
		claims.RunnerID = uuid.NewString()
	}
	claims.Subject = "apprunner:" + claims.RunnerID
	keySet, err := jws.NewKeySetFromSharedSecret(testKey)
	if err != nil {
		t.Fatalf("NewKeySetFromSharedSecret: %v", err)
	}
	token, err := jws.Sign(keySet, jws.NewClaims(jws.AudAppRunnerControlToken, time.Minute, claims))
	if err != nil {
		t.Fatalf("sign invalid-scope token: %v", err)
	}
	_, verifier := newSignerVerifier(testKey)
	if _, err := verifier.Verify(token); !errors.Is(err, ErrInvalidControlTokenScope) {
		t.Fatalf("Verify: got %v, want ErrInvalidControlTokenScope", err)
	}
}

func TestVerifyRejectsForeignSignature(t *testing.T) {
	signer, _ := newSignerVerifier(testKey)
	token, _, err := signer.IssueControlToken(RunnerScope{EnvironmentID: uuid.New(), RunnerID: uuid.New()})
	if err != nil {
		t.Fatalf("IssueControlToken: %v", err)
	}

	_, foreign := newSignerVerifier("a-different-key")
	if _, err := foreign.Verify(token); !errors.Is(err, ErrInvalidControlToken) {
		t.Fatalf("foreign signature: got %v, want ErrInvalidControlToken", err)
	}
}

func TestVerifyRejectsMissingToken(t *testing.T) {
	_, verifier := newSignerVerifier(testKey)
	if _, err := verifier.Verify(""); !errors.Is(err, ErrMissingBearerToken) {
		t.Fatalf("empty token: got %v, want ErrMissingBearerToken", err)
	}
}

func TestUnconfiguredKeySet(t *testing.T) {
	signer, verifier := newSignerVerifier("")
	if _, _, err := signer.IssueControlToken(RunnerScope{EnvironmentID: uuid.New(), RunnerID: uuid.New()}); !errors.Is(err, ErrControlTokenNotConfigured) {
		t.Fatalf("sign without key: got %v", err)
	}
	if _, err := verifier.Verify("any.token.value"); !errors.Is(err, ErrControlTokenNotConfigured) {
		t.Fatalf("verify without key: got %v", err)
	}
}

func TestKeyRotationVerifiesPreviousKey(t *testing.T) {
	oldSigner := NewSigner(NewKeySet("old-key"))
	token, _, err := oldSigner.IssueControlToken(RunnerScope{EnvironmentID: uuid.New(), RunnerID: uuid.New()})
	if err != nil {
		t.Fatalf("IssueControlToken: %v", err)
	}
	rotated := NewVerifier(NewKeySet("new-key", "old-key"))
	if _, err := rotated.Verify(token); err != nil {
		t.Fatalf("rotated verify of previous-key token: %v", err)
	}
}

func TestRunnerScopeContextRoundTrip(t *testing.T) {
	scope := &RunnerScope{EnvironmentID: uuid.New(), RunnerID: uuid.New()}
	ctx := ContextWithRunnerScope(t.Context(), scope)
	got, ok := RunnerScopeFromContext(ctx)
	if !ok || got.EnvironmentID != scope.EnvironmentID {
		t.Fatalf("scope round trip failed: %+v ok=%v", got, ok)
	}
	if _, ok := RunnerScopeFromContext(t.Context()); ok {
		t.Fatal("expected no scope in bare context")
	}
}
