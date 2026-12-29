package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/app-runner-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
)

const trustTestSecret = "apprunner-trust-test-secret"

func TestRecordResponseModeCarriesTheModeToTheFilter(t *testing.T) {
	for _, mode := range []string{apprunner.ResponseModeBlocking, apprunner.ResponseModeStreaming} {
		t.Run(mode, func(t *testing.T) {
			ctx, recorded := contextWithResponseMode(context.Background())
			recordResponseMode(ctx, mode)
			require.Equal(t, mode, recorded.get())
		})
	}
}

func signedTrustRequest(t *testing.T, secret string, scope runtimeidentity.Scope) *http.Request {
	t.Helper()
	signer, err := runtimeidentity.NewSigner(secret)
	require.NoError(t, err)
	token, err := signer.Issue(scope)
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/v1/workflows/run", nil)
	req.Header.Set(runtimeidentity.Header, token)
	return req
}

func newTrustVerifier(t *testing.T) *runtimeidentity.Verifier {
	t.Helper()
	verifier, err := runtimeidentity.NewVerifier(trustTestSecret)
	require.NoError(t, err)
	return verifier
}

func TestRequireTrustedIdentityReturnsGenericUnauthorized(t *testing.T) {
	requests := map[string]func(*testing.T) *http.Request{
		"missing token": func(_ *testing.T) *http.Request {
			return httptest.NewRequest(http.MethodPost, "/v1/workflows/run", nil)
		},
		"forged token": func(t *testing.T) *http.Request {
			return signedTrustRequest(t, "a-different-secret", runtimeidentity.Scope{
				AppID: "app", TenantID: "tenant", EnvironmentID: "env", DeploymentID: "deployment", RevisionID: "revision",
				InvokeFrom: runtimeidentity.InvokeFromServiceAPI,
			})
		},
		"malformed token": func(_ *testing.T) *http.Request {
			req := httptest.NewRequest(http.MethodPost, "/v1/workflows/run", nil)
			req.Header.Set(runtimeidentity.Header, "malformed-runtime-identity")
			return req
		},
	}

	for name, newRequest := range requests {
		t.Run(name, func(t *testing.T) {
			handler := requireTrustedIdentity(newTrustVerifier(t))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Fatal("handler must not run for an untrusted request")
			}))
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, newRequest(t))

			require.Equal(t, http.StatusUnauthorized, rec.Code)
			require.Equal(t, "application/json; charset=utf-8", rec.Header().Get("Content-Type"))
			// The runner verifies a gateway-signed header, not a bearer token, so it
			// must not send a caller off to refresh a credential it never reads.
			require.Empty(t, rec.Header().Get("WWW-Authenticate"))
			require.JSONEq(t,
				`{"code":"trust_signature_invalid","message":"untrusted runtime request","status":401}`,
				rec.Body.String())
		})
	}
}

func TestRequireTrustedIdentityPassesAndInjectsIdentity(t *testing.T) {
	verifier := newTrustVerifier(t)
	want := runtimeidentity.Scope{
		AppID: "app-1", TenantID: "tenant-1", EnvironmentID: "env-1",
		DeploymentID: "deployment-1", RevisionID: "revision-1",
		InvokeFrom: runtimeidentity.InvokeFromServiceAPI,
	}

	var (
		got   runtimeidentity.Identity
		gotOK bool
	)
	handler := requireTrustedIdentity(verifier)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, gotOK = runtimeidentity.IdentityFromContext(r.Context())
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, signedTrustRequest(t, trustTestSecret, want))

	require.Equal(t, http.StatusOK, rec.Code)
	require.True(t, gotOK, "verified identity must be in context")
	require.Equal(t, want.AppID, got.AppID)
	require.Equal(t, want.EnvironmentID, got.EnvironmentID)
	require.Equal(t, want.DeploymentID, got.DeploymentID)
	require.Equal(t, want.RevisionID, got.RevisionID)
}

func TestNewRuntimeHTTPServerRejectsMissingInnerSecret(t *testing.T) {
	_, err := NewRuntimeHTTPServer(&conf.Server{}, nil)

	require.ErrorIs(t, err, runtimeidentity.ErrNotConfigured)
	require.ErrorContains(t, err, "create runtime identity verifier")
}
