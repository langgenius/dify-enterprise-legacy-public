package data

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	"github.com/stretchr/testify/require"
)

func TestModelCredentialActivator_UsesScopedDifyEndpoint(t *testing.T) {
	workspaceID, credentialID := uuid.NewString(), uuid.NewString()
	type request struct {
		method, path, key string
		body              map[string]any
		err               error
	}
	calls := make(chan request, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		err := json.NewDecoder(r.Body).Decode(&body)
		calls <- request{r.Method, r.URL.Path, r.Header.Get("X-Inner-Api-Key"), body, err}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"credential_id": credentialID})
	}))
	t.Cleanup(server.Close)

	activator, err := NewModelCredentialActivator(&conf.Data{DifyInnerApi: &conf.Data_DifyInnerApi{
		Endpoint: server.URL, ApiKey: "test-key",
	}})
	require.NoError(t, err)
	require.True(t, activator.Enabled())

	for _, kind := range []string{"provider", "model"} {
		t.Run(kind, func(t *testing.T) {
			modelType, modelName := "", ""
			expectedTarget := map[string]any{"scope": kind}
			if kind == "model" {
				modelType, modelName = "llm", "student-model"
				expectedTarget["model_type"] = modelType
				expectedTarget["model"] = modelName
			}
			require.NoError(t, activator.Activate(t.Context(), workspaceID, "school/plugin/provider", credentialID, modelType, modelName))
			call := <-calls
			require.NoError(t, call.err)
			require.Equal(t, http.MethodPost, call.method)
			require.Equal(t, "/inner/api/enterprise/model-credentials/activate", call.path)
			require.Equal(t, "test-key", call.key)
			require.Equal(t, map[string]any{
				"tenant_id": workspaceID, "credential_id": credentialID,
				"provider": "school/plugin/provider", "target": expectedTarget,
			}, call.body)
		})
	}
}
