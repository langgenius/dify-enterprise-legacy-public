package runtimeidentity

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/util/jws"
)

const testSecret = "runtimeidentity-test-secret"

func testNow() time.Time {
	return time.Date(2026, time.August, 17, 12, 0, 0, 0, time.UTC)
}

func newSignerVerifier(t *testing.T, now time.Time) (*Signer, *Verifier) {
	t.Helper()
	signer, err := NewSigner(testSecret)
	require.NoError(t, err)
	verifier, err := NewVerifier(testSecret)
	require.NoError(t, err)
	signer.now = func() time.Time { return now }
	verifier.now = func() time.Time { return now }
	return signer, verifier
}

func serviceAPIScope() Scope {
	return Scope{
		TenantID:      "tenant",
		AppID:         "app",
		EnvironmentID: "environment",
		DeploymentID:  "deployment",
		RevisionID:    "revision",
		InvokeFrom:    InvokeFromServiceAPI,
	}
}

func webAppScope() Scope {
	scope := serviceAPIScope()
	scope.InvokeFrom = InvokeFromWebApp
	scope.UserID = "end-user"
	scope.UserFrom = UserFromEndUser
	scope.UserAuthType = UserAuthTypeExternal
	return scope
}

func workflowTaskScope() Scope {
	scope := serviceAPIScope()
	scope.TaskID = "11111111-1111-1111-1111-111111111111"
	scope.Generation = 7
	return scope
}

func signIdentity(t *testing.T, audience string, now time.Time, identity Identity) string {
	t.Helper()
	keys, err := jws.NewKeySetFromSharedSecret(testSecret)
	require.NoError(t, err)
	token, err := jws.Sign(keys, jws.NewClaimsAt(audience, now, now.Add(RequestIdentityLifetime), identity))
	require.NoError(t, err)
	return token
}

func TestIssueVerifyRoundTrip(t *testing.T) {
	now := testNow()
	signer, verifier := newSignerVerifier(t, now)

	for name, scope := range map[string]Scope{
		"service api":   serviceAPIScope(),
		"web app":       webAppScope(),
		"workflow task": workflowTaskScope(),
	} {
		t.Run(name, func(t *testing.T) {
			token, err := signer.Issue(scope)
			require.NoError(t, err)
			require.LessOrEqual(t, len(token), maxIdentitySize)

			identity, err := verifier.Verify(token)
			require.NoError(t, err)
			require.Equal(t, now.Unix(), identity.IssuedAt)
			require.Equal(t, now.Add(RequestIdentityLifetime).Unix(), identity.ExpiresAt)
			require.Equal(t, scope, identity.Scope())
		})
	}
}

func TestIssueUsesOneTimeAnchor(t *testing.T) {
	now := testNow()
	signer, err := NewSigner(testSecret)
	require.NoError(t, err)
	verifier, err := NewVerifier(testSecret)
	require.NoError(t, err)
	verifier.now = func() time.Time { return now }
	calls := 0
	signer.now = func() time.Time {
		calls++
		return now.Add(time.Duration(calls-1) * time.Hour)
	}

	token, err := signer.Issue(serviceAPIScope())
	require.NoError(t, err)
	require.Equal(t, 1, calls)

	identity, err := verifier.Verify(token)
	require.NoError(t, err)
	require.Equal(t, now.Unix(), identity.IssuedAt)
}

func TestIssueRejectsOversizedToken(t *testing.T) {
	signer, _ := newSignerVerifier(t, testNow())
	scope := webAppScope()
	scope.UserID = strings.Repeat("x", maxIdentitySize)

	token, err := signer.Issue(scope)
	require.Empty(t, token)
	require.ErrorIs(t, err, ErrInvalid)
}

func TestIssueRejectsInvalidScope(t *testing.T) {
	tests := []struct {
		name   string
		base   Scope
		mutate func(*Scope)
	}{
		{name: "missing tenant", base: serviceAPIScope(), mutate: func(scope *Scope) {
			scope.TenantID = ""
		}},
		{name: "missing app", base: serviceAPIScope(), mutate: func(scope *Scope) {
			scope.AppID = ""
		}},
		{name: "missing environment", base: serviceAPIScope(), mutate: func(scope *Scope) {
			scope.EnvironmentID = ""
		}},
		{name: "missing deployment", base: serviceAPIScope(), mutate: func(scope *Scope) {
			scope.DeploymentID = ""
		}},
		{name: "missing revision", base: serviceAPIScope(), mutate: func(scope *Scope) {
			scope.RevisionID = ""
		}},
		{name: "whitespace scope", base: serviceAPIScope(), mutate: func(scope *Scope) {
			scope.AppID = " app "
		}},
		{name: "service api with user", base: serviceAPIScope(), mutate: func(scope *Scope) {
			scope.UserID = "user"
			scope.UserFrom = UserFromEndUser
		}},
		{name: "web app missing user", base: serviceAPIScope(), mutate: func(scope *Scope) {
			scope.InvokeFrom = InvokeFromWebApp
		}},
		{name: "web app whitespace user", base: webAppScope(), mutate: func(scope *Scope) {
			scope.UserID = " user "
		}},
		{name: "web app account user_from", base: webAppScope(), mutate: func(scope *Scope) {
			scope.UserFrom = UserFromAccount
		}},
		{name: "web app missing auth type", base: webAppScope(), mutate: func(scope *Scope) {
			scope.UserAuthType = ""
		}},
		{name: "web app unknown auth type", base: webAppScope(), mutate: func(scope *Scope) {
			scope.UserAuthType = "sso"
		}},
		{name: "service api with auth type", base: serviceAPIScope(), mutate: func(scope *Scope) {
			scope.UserAuthType = UserAuthTypePublic
		}},
		{name: "unsupported production source", base: serviceAPIScope(), mutate: func(scope *Scope) {
			scope.InvokeFrom = InvokeFromDebugger
		}},
		{name: "task missing generation", base: serviceAPIScope(), mutate: func(scope *Scope) {
			scope.TaskID = "11111111-1111-1111-1111-111111111111"
		}},
		{name: "generation missing task", base: serviceAPIScope(), mutate: func(scope *Scope) {
			scope.Generation = 1
		}},
		{name: "invalid task id", base: serviceAPIScope(), mutate: func(scope *Scope) {
			scope.TaskID = "not-a-task-id"
			scope.Generation = 1
		}},
	}

	signer, _ := newSignerVerifier(t, testNow())
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scope := tt.base
			tt.mutate(&scope)
			_, err := signer.Issue(scope)
			require.ErrorIs(t, err, ErrInvalid)
		})
	}
}

func TestVerifyRejectsTamperedToken(t *testing.T) {
	now := testNow()
	signer, verifier := newSignerVerifier(t, now)
	token, err := signer.Issue(webAppScope())
	require.NoError(t, err)
	tampered := []byte(token)
	tampered[len(tampered)/2] ^= 1

	_, err = verifier.Verify(string(tampered))
	require.ErrorIs(t, err, ErrInvalid)
}

func TestVerifyRejectsForeignKey(t *testing.T) {
	now := testNow()
	signer, _ := newSignerVerifier(t, now)
	verifier, err := NewVerifier("different-secret")
	require.NoError(t, err)
	verifier.now = func() time.Time { return now }
	token, err := signer.Issue(serviceAPIScope())
	require.NoError(t, err)

	_, err = verifier.Verify(token)
	require.ErrorIs(t, err, ErrInvalid)
}

func TestVerifyEnforcesTimeBoundaries(t *testing.T) {
	now := testNow()
	signer, verifier := newSignerVerifier(t, now)
	token, err := signer.Issue(serviceAPIScope())
	require.NoError(t, err)

	t.Run("before expiration", func(t *testing.T) {
		verifier.now = func() time.Time { return now.Add(RequestIdentityLifetime - time.Second) }
		_, err := verifier.Verify(token)
		require.NoError(t, err)
	})
	t.Run("at expiration", func(t *testing.T) {
		verifier.now = func() time.Time { return now.Add(RequestIdentityLifetime) }
		_, err := verifier.Verify(token)
		require.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("at future skew", func(t *testing.T) {
		signer.now = func() time.Time { return now.Add(DefaultFutureSkew) }
		verifier.now = func() time.Time { return now }
		futureToken, err := signer.Issue(serviceAPIScope())
		require.NoError(t, err)
		_, err = verifier.Verify(futureToken)
		require.NoError(t, err)
	})
	t.Run("beyond future skew", func(t *testing.T) {
		signer.now = func() time.Time { return now.Add(DefaultFutureSkew + time.Second) }
		verifier.now = func() time.Time { return now }
		futureToken, err := signer.Issue(serviceAPIScope())
		require.NoError(t, err)
		_, err = verifier.Verify(futureToken)
		require.ErrorIs(t, err, ErrInvalid)
	})
}

// RequestIdentityLifetime is the ceiling on how long an issued identity may live,
// not the only lifetime that verifies: a shorter one is honoured, one that
// outlives the ceiling or runs backwards is not.
func TestVerifyBoundsIdentityLifetime(t *testing.T) {
	now := testNow()
	_, verifier := newSignerVerifier(t, now)
	issued := Identity{
		TenantID:      "tenant",
		AppID:         "app",
		EnvironmentID: "environment",
		DeploymentID:  "deployment",
		RevisionID:    "revision",
		InvokeFrom:    InvokeFromServiceAPI,
		IssuedAt:      now.Unix(),
	}

	tests := map[string]struct {
		expiresAt time.Time
		wantErr   bool
	}{
		"at the ceiling":     {expiresAt: now.Add(RequestIdentityLifetime)},
		"under the ceiling":  {expiresAt: now.Add(10 * time.Second)},
		"over the ceiling":   {expiresAt: now.Add(RequestIdentityLifetime + time.Second), wantErr: true},
		"same second issued": {expiresAt: now, wantErr: true},
		"before issued":      {expiresAt: now.Add(-time.Second), wantErr: true},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			identity := issued
			identity.ExpiresAt = tt.expiresAt.Unix()
			_, err := verifier.Verify(signIdentity(t, jws.AudAppRunnerRuntimeIdentity, now, identity))
			if tt.wantErr {
				require.ErrorIs(t, err, ErrInvalid)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestVerifyRejectsInvalidTokenShape(t *testing.T) {
	_, verifier := newSignerVerifier(t, testNow())

	for name, token := range map[string]string{
		"empty":     "",
		"malformed": "not-a-jws",
		"oversized": strings.Repeat("x", maxIdentitySize+1),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := verifier.Verify(token)
			require.ErrorIs(t, err, ErrInvalid)
		})
	}
}

func TestVerifyRejectsWrongAudience(t *testing.T) {
	now := testNow()
	_, verifier := newSignerVerifier(t, now)
	identity := Identity{
		TenantID:      "tenant",
		AppID:         "app",
		EnvironmentID: "environment",
		DeploymentID:  "deployment",
		RevisionID:    "revision",
		InvokeFrom:    InvokeFromServiceAPI,
		IssuedAt:      now.Unix(),
	}

	_, err := verifier.Verify(signIdentity(t, jws.AudAppRunnerControlToken, now, identity))
	require.ErrorIs(t, err, ErrInvalid)
}

func TestConstructorsRejectEmptySecret(t *testing.T) {
	for name, secret := range map[string]string{
		"empty":      "",
		"whitespace": " \t\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := NewSigner(secret)
			require.ErrorIs(t, err, ErrNotConfigured)
			_, err = NewVerifier(secret)
			require.ErrorIs(t, err, ErrNotConfigured)
		})
	}
}

func TestIdentityContextRoundTrip(t *testing.T) {
	identity := Identity{AppID: "app", TenantID: "tenant", EnvironmentID: "environment"}
	ctx := ContextWithIdentity(t.Context(), identity)
	identity.AppID = "changed"

	got, ok := IdentityFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, "app", got.AppID)
	_, ok = IdentityFromContext(t.Context())
	require.False(t, ok)
}
