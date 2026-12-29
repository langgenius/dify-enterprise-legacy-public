package biz

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

const testClientID = "dify-ee"

type testIdP struct {
	server     *httptest.Server
	key        *rsa.PrivateKey
	issuerURL  string
	jwksStatus int
}

func newTestIdP(t *testing.T) *testIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	idp := &testIdP{key: key}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer":   idp.issuer(),
			"jwks_uri": idp.issuer() + "/jwks",
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		if idp.jwksStatus == -1 {
			// Outlive the caller's deadline; go-oidc keeps fetching after it.
			time.Sleep(500 * time.Millisecond)
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if idp.jwksStatus != 0 {
			w.WriteHeader(idp.jwksStatus)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA",
			"alg": "RS256",
			"use": "sig",
			"n":   base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	idp.server = httptest.NewServer(mux)
	t.Cleanup(idp.server.Close)
	return idp
}

func (idp *testIdP) issuer() string {
	if idp.issuerURL != "" {
		return idp.issuerURL
	}
	return idp.server.URL
}

type rewriteHostTransport struct {
	server *httptest.Server
}

func (t rewriteHostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme = "http"
	req.URL.Host = strings.TrimPrefix(t.server.URL, "http://")
	return t.server.Client().Transport.RoundTrip(req)
}

func (idp *testIdP) oidcProvider() MCPIdentityProvider {
	return MCPIdentityProvider{IssuerURL: idp.issuer(), ClientID: testClientID, HTTPClient: idp.server.Client()}
}

func (idp *testIdP) idToken(t *testing.T, edit func(jwt.MapClaims)) string {
	t.Helper()
	claims := jwt.MapClaims{
		"iss":   idp.issuer(),
		"aud":   testClientID,
		"sub":   "user-sub",
		"email": "alice@example.com",
		"iat":   time.Now().Unix(),
		"exp":   time.Now().Add(time.Hour).Unix(),
	}
	if edit != nil {
		edit(claims)
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(idp.key)
	require.NoError(t, err)
	return token
}

func verifierWith(providers ...MCPIdentityProvider) *mcpIdentityVerifier {
	return &mcpIdentityVerifier{
		providers: func(context.Context) ([]MCPIdentityProvider, error) { return providers, nil },
	}
}

func TestMCPIdentityVerifier_Verify(t *testing.T) {
	workspace := newTestIdP(t)
	external := newTestIdP(t)
	unknown := newTestIdP(t)
	down := newTestIdP(t)
	down.server.Close()

	cases := []struct {
		name      string
		providers []MCPIdentityProvider
		token     string
		wantEmail string
	}{
		{
			name:      "id token from the workspace IdP",
			providers: []MCPIdentityProvider{workspace.oidcProvider(), external.oidcProvider()},
			token:     workspace.idToken(t, nil),
			wantEmail: "alice@example.com",
		},
		{
			name:      "id token from the external web IdP",
			providers: []MCPIdentityProvider{workspace.oidcProvider(), external.oidcProvider()},
			token:     external.idToken(t, func(c jwt.MapClaims) { c["email"] = "bob@example.com" }),
			wantEmail: "bob@example.com",
		},
		{
			name:      "email is used over preferred_username",
			providers: []MCPIdentityProvider{workspace.oidcProvider()},
			token: workspace.idToken(t, func(c jwt.MapClaims) {
				c["preferred_username"] = "alice@corp.onmicrosoft.com"
			}),
			wantEmail: "alice@example.com",
		},
		{
			name:      "no email claim, only preferred_username",
			providers: []MCPIdentityProvider{workspace.oidcProvider()},
			token: workspace.idToken(t, func(c jwt.MapClaims) {
				delete(c, "email")
				c["preferred_username"] = "alice@corp.onmicrosoft.com"
			}),
		},
		{
			name:      "audience is another client",
			providers: []MCPIdentityProvider{workspace.oidcProvider()},
			token:     workspace.idToken(t, func(c jwt.MapClaims) { c["aud"] = "other-client" }),
		},
		{
			name:      "expired",
			providers: []MCPIdentityProvider{workspace.oidcProvider()},
			token:     workspace.idToken(t, func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Minute).Unix() }),
		},
		{
			name:      "claims the workspace issuer but signed by another key",
			providers: []MCPIdentityProvider{workspace.oidcProvider(), external.oidcProvider()},
			token:     external.idToken(t, func(c jwt.MapClaims) { c["iss"] = workspace.issuer() }),
		},
		{
			name:      "id token from an issuer that is not configured",
			providers: []MCPIdentityProvider{workspace.oidcProvider(), external.oidcProvider()},
			token:     unknown.idToken(t, nil),
		},
		{
			name:      "opaque access token is rejected without contacting an IdP",
			providers: []MCPIdentityProvider{down.oidcProvider()},
			token:     "workspace-access",
		},
		{
			name:      "unsigned token claiming the workspace issuer",
			providers: []MCPIdentityProvider{workspace.oidcProvider()},
			token: func() string {
				token, err := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{
					"iss": workspace.issuer(), "aud": testClientID, "email": "alice@example.com",
					"exp": time.Now().Add(time.Hour).Unix(),
				}).SignedString(jwt.UnsafeAllowNoneSignatureType)
				require.NoError(t, err)
				return token
			}(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			email, err := verifierWith(tc.providers...).Verify(context.Background(), tc.token)

			if tc.wantEmail == "" {
				require.ErrorIs(t, err, ErrInvalidIdentityToken)
				require.False(t, IsSSODisabled(err))
				require.Empty(t, email)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.wantEmail, email)
			}
		})
	}
}

func TestMCPIdentityVerifier_AcceptsGoogleIssuerWithoutScheme(t *testing.T) {
	google := newTestIdP(t)
	google.issuerURL = "https://accounts.google.com"
	provider := MCPIdentityProvider{
		IssuerURL:  google.issuerURL,
		ClientID:   testClientID,
		HTTPClient: &http.Client{Transport: rewriteHostTransport{server: google.server}},
	}

	email, err := verifierWith(provider).Verify(context.Background(), google.idToken(t, func(c jwt.MapClaims) {
		c["iss"] = "accounts.google.com"
	}))

	require.NoError(t, err)
	require.Equal(t, "alice@example.com", email)
}

func TestMCPIdentityVerifier_IdPFailureIsNotAnInvalidToken(t *testing.T) {
	for _, status := range []int{http.StatusBadGateway, http.StatusTooManyRequests} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			idp := newTestIdP(t)
			idp.jwksStatus = status

			_, err := verifierWith(idp.oidcProvider()).Verify(context.Background(), idp.idToken(t, nil))

			require.Error(t, err)
			require.False(t, errors.Is(err, ErrInvalidIdentityToken), "got %v", err)
			require.False(t, IsSSODisabled(err))
		})
	}
}

func TestMCPIdentityVerifier_CanceledWhileFetchingJWKS(t *testing.T) {
	idp := newTestIdP(t)
	idp.jwksStatus = -1
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	_, err := verifierWith(idp.oidcProvider()).Verify(ctx, idp.idToken(t, nil))

	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestMCPIdentityVerifier_SSODisabled(t *testing.T) {
	cases := []struct {
		name      string
		providers func(context.Context) ([]MCPIdentityProvider, error)
	}{
		{
			name:      "no OIDC IdP",
			providers: func(context.Context) ([]MCPIdentityProvider, error) { return nil, nil },
		},
		{
			name: "settings unreadable",
			providers: func(context.Context) ([]MCPIdentityProvider, error) {
				return nil, errors.New("db down")
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := (&mcpIdentityVerifier{providers: tc.providers}).Verify(context.Background(), "any")

			require.True(t, IsSSODisabled(err))
			require.False(t, errors.Is(err, ErrInvalidIdentityToken))
		})
	}
}
