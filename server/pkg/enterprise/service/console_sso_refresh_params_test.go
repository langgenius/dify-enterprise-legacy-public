package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
)

// authURLValues renders the query params that opts emit on an authorization
// request, so tests can assert on them without an IdP round-trip.
func authURLValues(t *testing.T, opts []oauth2.AuthCodeOption) url.Values {
	t.Helper()
	cfg := &oauth2.Config{
		ClientID: "cid",
		Endpoint: oauth2.Endpoint{AuthURL: "https://idp.example/authorize"},
	}
	u, err := url.Parse(cfg.AuthCodeURL("state", opts...))
	require.NoError(t, err)
	return u.Query()
}

func TestRefreshTokenAuthParams_OfflineAccessUnsupported_AddsFallback(t *testing.T) {
	// IdPs that don't support the offline_access scope (Google, Cognito, …)
	// must get access_type=offline + prompt=consent so a refresh_token is issued.
	vals := authURLValues(t, refreshTokenAuthParams(false))
	require.Equal(t, "offline", vals.Get("access_type"))
	require.Equal(t, "consent", vals.Get("prompt"))
}

func TestRefreshTokenAuthParams_OfflineAccessSupported_NoExtraParams(t *testing.T) {
	// Spec-compliant IdPs release a refresh_token via offline_access, so no
	// extra authorization params are added (behaviour unchanged).
	require.Empty(t, refreshTokenAuthParams(true))
}

func TestOAuth2ScopesRequestRefresh(t *testing.T) {
	// Standard refresh-capable scope lists → no fallback needed.
	for _, scopes := range []string{
		"openid,email,offline_access",
		"openid, profile, offline_access",
		"api,refresh_token", // Salesforce
		"refresh_token",
	} {
		require.True(t, oauth2ScopesRequestRefresh(scopes), "scopes=%q", scopes)
	}
	// No refresh-granting scope present → fallback params needed.
	for _, scopes := range []string{
		"openid,email,profile",
		"openid",
		"",
	} {
		require.False(t, oauth2ScopesRequestRefresh(scopes), "scopes=%q", scopes)
	}
}

func TestOIDCSupportsOfflineAccess_NilProvider_AssumesSupported(t *testing.T) {
	// Unknown discovery → don't second-guess a compliant IdP; assume supported
	// so no fallback params are added.
	require.True(t, oidcSupportsOfflineAccess(nil))
}

// newDiscoveryProvider stands up a minimal OIDC discovery endpoint advertising
// the given scopes_supported and builds a real *oidc.Provider against it, so
// the capability check exercises provider.Claims() end-to-end.
//
// Pass scopesSupported=nil to omit the field entirely.
func newDiscoveryProvider(t *testing.T, scopesSupported []string, includeScopesField bool) *oidc.Provider {
	t.Helper()
	var issuer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/.well-known/openid-configuration", r.URL.Path)
		doc := map[string]any{
			"issuer":                                issuer,
			"authorization_endpoint":                issuer + "/authorize",
			"token_endpoint":                        issuer + "/token",
			"jwks_uri":                              issuer + "/jwks",
			"response_types_supported":              []string{"code"},
			"subject_types_supported":               []string{"public"},
			"id_token_signing_alg_values_supported": []string{"RS256"},
		}
		if includeScopesField {
			doc["scopes_supported"] = scopesSupported
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(doc)
	}))
	t.Cleanup(srv.Close)
	issuer = srv.URL

	provider, err := oidc.NewProvider(context.Background(), issuer)
	require.NoError(t, err)
	return provider
}

func TestOIDCSupportsOfflineAccess_FromDiscovery(t *testing.T) {
	t.Run("compliant IdP advertises offline_access → supported", func(t *testing.T) {
		p := newDiscoveryProvider(t, []string{"openid", "email", "profile", "offline_access"}, true)
		require.True(t, oidcSupportsOfflineAccess(p))
		// And so no fallback authorization params are added.
		require.Empty(t, refreshTokenAuthParams(oidcSupportsOfflineAccess(p)))
	})

	t.Run("Google-like IdP omits offline_access → not supported", func(t *testing.T) {
		// Mirrors Google's real discovery: scopes_supported = [openid, email, profile].
		p := newDiscoveryProvider(t, []string{"openid", "email", "profile"}, true)
		require.False(t, oidcSupportsOfflineAccess(p))
		// Fallback params (access_type=offline + prompt=consent) must be emitted.
		vals := authURLValues(t, refreshTokenAuthParams(oidcSupportsOfflineAccess(p)))
		require.Equal(t, "offline", vals.Get("access_type"))
		require.Equal(t, "consent", vals.Get("prompt"))
	})

	t.Run("discovery omits scopes_supported → assume supported", func(t *testing.T) {
		p := newDiscoveryProvider(t, nil, false)
		require.True(t, oidcSupportsOfflineAccess(p))
	})
}
