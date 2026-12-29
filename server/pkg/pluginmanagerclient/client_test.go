package pluginmanagerclient

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
)

func TestNewValidatesConfig(t *testing.T) {
	tests := []struct {
		name    string
		config  Config
		wantErr string
	}{
		{
			name:    "missing endpoint",
			config:  Config{APIKey: "secret", Timeout: time.Second},
			wantErr: "endpoint is required",
		},
		{
			name:    "missing API key",
			config:  Config{Endpoint: "http://plugin-manager", Timeout: time.Second},
			wantErr: "API key is required",
		},
		{
			name:    "non-positive timeout",
			config:  Config{Endpoint: "http://plugin-manager", APIKey: "secret"},
			wantErr: "timeout must be positive",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := New(tt.config)
			require.Nil(t, client)
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestClientUsesAuthenticatedInnerHTTPAPI(t *testing.T) {
	tenantID := uuid.New()
	requests := make(chan requestRecord, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		decodeErr := json.NewDecoder(r.Body).Decode(&body)
		requests <- requestRecord{
			path:      r.URL.Path,
			apiKey:    r.Header.Get(v1.InnerAPISecretHeader),
			pluginID:  body["pluginId"],
			tenantID:  body["tenantId"],
			decodeErr: decodeErr,
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	t.Cleanup(server.Close)

	client, err := New(Config{
		Endpoint: server.URL,
		APIKey:   "test-secret",
		Timeout:  time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(client.Close)

	_, err = client.Tool(t.Context(), tenantID, "langgenius/google")
	require.NoError(t, err)
	_, err = client.Model(t.Context(), tenantID, "langgenius/openai")
	require.NoError(t, err)

	toolRequest := <-requests
	require.NoError(t, toolRequest.decodeErr)
	require.Equal(t, requestRecord{
		path:     "/v1/plugin-manager/inner/get-installed-tool-for-tenant",
		apiKey:   "test-secret",
		pluginID: "langgenius/google",
		tenantID: tenantID.String(),
	}, toolRequest)
	modelRequest := <-requests
	require.NoError(t, modelRequest.decodeErr)
	require.Equal(t, requestRecord{
		path:     "/v1/plugin-manager/inner/get-installed-model-for-tenant",
		apiKey:   "test-secret",
		pluginID: "langgenius/openai",
		tenantID: tenantID.String(),
	}, modelRequest)
}

type requestRecord struct {
	path      string
	apiKey    string
	pluginID  string
	tenantID  string
	decodeErr error
}
