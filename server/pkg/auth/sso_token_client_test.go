package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func newStubIdP(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(func() { srv.Close() })
	return srv
}

func TestSSOTokenClient_Refresh_SendsGrantWithoutResource(t *testing.T) {
	var captured url.Values
	idp := newStubIdP(t, func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		captured = r.PostForm
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id_token":      "new-id-token",
			"access_token":  "new-access",
			"refresh_token": "rt-v2",
			"expires_in":    3600.0,
			"token_type":    "Bearer",
		})
	})

	c := NewSSOTokenClient(SSOTokenClientConfig{
		TokenEndpoint: idp.URL,
		ClientID:      "dify-enterprise",
		ClientSecret:  "secret",
	})

	resp, err := c.Refresh(context.Background(), "rt-v1", RefreshOptions{
		Scopes: []string{"openid", "email"},
	})
	require.NoError(t, err)
	require.NotNil(t, resp)

	require.Equal(t, "refresh_token", captured.Get("grant_type"))
	require.Equal(t, "rt-v1", captured.Get("refresh_token"))
	require.Equal(t, "dify-enterprise", captured.Get("client_id"))
	require.Equal(t, "secret", captured.Get("client_secret"))
	// Entra ID v2.0 rejects a resource that doesn't match the requested scopes.
	require.False(t, captured.Has("resource"))
	require.Equal(t, "openid email", captured.Get("scope"))

	require.Equal(t, "new-id-token", resp.IDToken)
	require.Equal(t, "new-access", resp.AccessToken)
	require.Equal(t, "rt-v2", resp.RefreshToken)
	require.Equal(t, "Bearer", resp.TokenType)

	gotOffset := time.Until(resp.ExpiresAt)
	require.GreaterOrEqual(t, gotOffset, 55*time.Minute)
	require.LessOrEqual(t, gotOffset, 65*time.Minute)
}

func TestSSOTokenClient_Refresh_OmitsEmptyScopeAndSecret(t *testing.T) {
	var captured url.Values
	idp := newStubIdP(t, func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		captured = r.PostForm
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id_token": "x", "expires_in": 60.0})
	})

	c := NewSSOTokenClient(SSOTokenClientConfig{
		TokenEndpoint: idp.URL,
		ClientID:      "public-client",
	})
	_, err := c.Refresh(context.Background(), "rt", RefreshOptions{})
	require.NoError(t, err)

	require.Empty(t, captured.Get("client_secret"))
	require.Empty(t, captured.Get("scope"))
}

func TestSSOTokenClient_Refresh_InvalidGrant(t *testing.T) {
	idp := newStubIdP(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"refresh token revoked"}`))
	})

	c := NewSSOTokenClient(SSOTokenClientConfig{TokenEndpoint: idp.URL, ClientID: "x", ClientSecret: "y"})

	_, err := c.Refresh(context.Background(), "rt-dead", RefreshOptions{})
	require.Error(t, err)
	require.True(t, IsInvalidGrant(err), "want invalid_grant, got %v", err)
}

func TestSSOTokenClient_Refresh_ServerError(t *testing.T) {
	idp := newStubIdP(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`internal error`))
	})
	c := NewSSOTokenClient(SSOTokenClientConfig{TokenEndpoint: idp.URL, ClientID: "x"})
	_, err := c.Refresh(context.Background(), "rt", RefreshOptions{})
	require.Error(t, err)
	require.False(t, IsInvalidGrant(err))
}

func TestSSOTokenClient_Refresh_ContextCancelled(t *testing.T) {
	idp := newStubIdP(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(500 * time.Millisecond)
	})
	c := NewSSOTokenClient(SSOTokenClientConfig{TokenEndpoint: idp.URL, ClientID: "x"})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := c.Refresh(ctx, "rt", RefreshOptions{})
	require.Error(t, err)
}
