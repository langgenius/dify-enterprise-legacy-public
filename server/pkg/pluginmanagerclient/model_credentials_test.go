package pluginmanagerclient

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	adminapi "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/stretchr/testify/require"
)

func TestModelCredentialJobClientForwardsIdempotencyKey(t *testing.T) {
	type request struct {
		method, path, auth, idempotency string
	}
	calls := make(chan request, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls <- request{req.Method, req.URL.Path, req.Header.Get(v1.InnerAPISecretHeader), req.Header.Get("Idempotency-Key")}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"job_id":"b76d43ec-6c4c-4262-8ba1-d759a31b268f","status":"queued"}`))
	}))
	t.Cleanup(server.Close)
	client, err := New(Config{Endpoint: server.URL, APIKey: "test-key", Timeout: time.Second})
	require.NoError(t, err)
	t.Cleanup(client.Close)

	job, err := client.SubmitModelCredentialJob(t.Context(), "new-cohort", &adminapi.SubmitModelCredentialJobReq{Operation: "create_and_assign"})
	require.NoError(t, err)
	require.Equal(t, "queued", job.Status)
	require.Equal(t, request{http.MethodPost, "/admin-api/v1/model-credential-jobs", "test-key", "new-cohort"}, <-calls)
}
