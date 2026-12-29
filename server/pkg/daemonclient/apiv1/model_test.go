package apiv1

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	daemonclientErrors "github.com/langgenius/dify-enterprise/pkg/daemonclient/errors"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/utils"
	"github.com/stretchr/testify/require"
)

func TestCredentialValidationClassifiesUpstreamAuthenticationOnly(t *testing.T) {
	const placeholder = "synthetic-provider-detail"
	for _, tt := range []struct {
		name, daemonType, invokeType, message string
		rejected                              bool
	}{
		{"typed authorization", "PluginInvokeError", "InvokeAuthorizationError", placeholder, true},
		{"DeepSeek SDK unauthorized", "PluginInvokeError", "CredentialsValidateFailedError", "Credentials validation failed with status code 401 and response body " + placeholder, true},
		{"DeepSeek SDK rate limited", "PluginInvokeError", "CredentialsValidateFailedError", "Credentials validation failed with status code 429 and response body " + placeholder, false},
		{"DeepSeek SDK unavailable", "PluginInvokeError", "CredentialsValidateFailedError", "Credentials validation failed with status code 503 and response body " + placeholder, false},
		{"OpenAI unauthorized", "PluginInvokeError", "CredentialsValidateFailedError", "Error code: 401 - " + placeholder, true},
		{"rate limited", "PluginInvokeError", "CredentialsValidateFailedError", "Error code: 429 - " + placeholder, false},
		{"unavailable", "PluginInvokeError", "CredentialsValidateFailedError", "Error code: 503 - " + placeholder, false},
		{"daemon error", "PluginDaemonInnerError", "CredentialsValidateFailedError", "Error code: 401 - " + placeholder, false},
		{"unknown validation failure", "PluginInvokeError", "CredentialsValidateFailedError", placeholder, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := credentialValidationErrorSSE(t, tt.daemonType, tt.invokeType, tt.message)
			_, err := parseCredentialValidationResponse(body)
			require.Error(t, err)
			if tt.rejected {
				require.ErrorIs(t, err, daemonclientErrors.ErrModelCredentialUnauthorized)
			} else {
				require.NotErrorIs(t, err, daemonclientErrors.ErrModelCredentialUnauthorized)
			}
			require.NotContains(t, err.Error(), placeholder)
		})
	}
}

func credentialValidationErrorSSE(t *testing.T, daemonType, invokeType, message string) []byte {
	t.Helper()
	invoke, err := json.Marshal(pluginInvocationError{Type: invokeType, Message: message})
	require.NoError(t, err)
	envelope, err := json.Marshal(pluginInvocationError{Type: daemonType, Message: string(invoke)})
	require.NoError(t, err)
	data, err := json.Marshal(validationResponse{Code: -500, Message: string(envelope)})
	require.NoError(t, err)
	return fmt.Appendf(nil, "data: %s\n\n", data)
}

func TestCredentialValidationReadsBusinessErrorFromHTTPResult(t *testing.T) {
	for _, tt := range []struct {
		name     string
		status   int
		upstream int
		rejected bool
	}{
		{"model rejected the key", http.StatusOK, http.StatusUnauthorized, true},
		{"model rate limited", http.StatusOK, http.StatusTooManyRequests, false},
		{"model unavailable", http.StatusOK, http.StatusServiceUnavailable, false},
		{"daemon rejected the request", http.StatusUnauthorized, http.StatusUnauthorized, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const placeholder = "synthetic-provider-detail"
			message := fmt.Sprintf("Credentials validation failed with status code %d and response body %s", tt.upstream, placeholder)
			body := credentialValidationErrorSSE(t, "PluginInvokeError", "CredentialsValidateFailedError", message)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(tt.status)
				_, _ = w.Write(body)
			}))
			defer server.Close()

			transport, err := utils.NewHTTPClient(&utils.HTTPClientConfig{BaseURL: server.URL})
			require.NoError(t, err)
			client := ModelClient{Client: &Client{httpClient: transport}}
			for _, scope := range []string{"provider", "model"} {
				t.Run(scope, func(t *testing.T) {
					var validationErr error
					if scope == "provider" {
						_, validationErr = client.ValidateModelProviderCredentials(t.Context(), "tenant", "user", "test/model", "test", nil)
					} else {
						_, validationErr = client.ValidateModelCredentials(t.Context(), "tenant", "user", "test/model", "test", "llm", "model", nil)
					}
					require.Error(t, validationErr)
					if tt.rejected {
						require.ErrorIs(t, validationErr, daemonclientErrors.ErrModelCredentialUnauthorized)
					} else {
						require.NotErrorIs(t, validationErr, daemonclientErrors.ErrModelCredentialUnauthorized)
					}
					if tt.status == http.StatusOK {
						require.NotContains(t, validationErr.Error(), placeholder)
					}
				})
			}
		})
	}
}
