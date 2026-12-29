package service

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-kratos/kratos/v3/middleware/validate"
	khttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	adminapi "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
)

const (
	modelJobsPath = "/admin-api/v1/model-credential-jobs"
	toolJobsPath  = "/admin-api/v1/tool-credential-jobs"
)

func credentialJobRequest(t *testing.T, server http.Handler, path, key string, payload any, status int) []byte {
	t.Helper()
	method := http.MethodGet
	var body []byte
	if payload != nil {
		method = http.MethodPost
		var err error
		body, err = json.Marshal(payload)
		require.NoError(t, err)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, req)
	require.Equal(t, status, response.Code, "%s %s: %s", method, path, response.Body)
	return response.Body.Bytes()
}

func TestCredentialAssignmentHTTP(t *testing.T) {
	service, db := newCredentialJobTestService(t)
	server := khttp.NewServer(khttp.RequestDecoder(adminapi.DecodeRequestWithCredentialJobLimit), khttp.Middleware(validate.Validator()))
	adminapi.RegisterModelCredentialServiceHTTPServer(server, service)

	id := uuid.NewString()
	items := []*adminapi.ModelCredentialJobInput{
		{ItemRef: "student-a", WorkspaceId: uuid.NewString(), CredentialId: id},
		{ItemRef: "student-b", WorkspaceId: uuid.NewString(), CredentialId: id, Activate: true},
	}
	payload := map[string]any{"operation": "assign_existing", "plugin_id": "school/plugin", "plugin_version": "1.2.3", "items": items}
	for _, tc := range []struct{ path, other, key string }{
		{modelJobsPath, toolJobsPath, "model-assignment"},
		{toolJobsPath, modelJobsPath, "tool-assignment"},
	} {
		// The internal Plugin Manager returns 200. Enterprise translates job submissions to 202.
		raw := credentialJobRequest(t, server, tc.path, tc.key, payload, http.StatusOK)
		var submitted adminapi.SubmitModelCredentialJobReply
		require.NoError(t, json.Unmarshal(raw, &submitted))
		require.NotEmpty(t, submitted.JobId)
		require.Equal(t, "queued", submitted.Status)
		replay := credentialJobRequest(t, server, tc.path, tc.key, payload, http.StatusOK)
		require.JSONEq(t, string(raw), string(replay))
		items[1].Activate = false
		credentialJobRequest(t, server, tc.path, tc.key, payload, http.StatusConflict)
		items[1].Activate = true
		conflict := credentialJobRequest(t, server, tc.other, tc.key, payload, http.StatusConflict)
		require.Contains(t, string(conflict), "IDEMPOTENCY_KEY_CONFLICT")

		raw = credentialJobRequest(t, server, tc.path+"/"+submitted.JobId, "", nil, http.StatusOK)
		var job adminapi.GetModelCredentialJobReply
		require.NoError(t, json.Unmarshal(raw, &job))
		require.Equal(t, submitted.JobId, job.JobId)
		require.Equal(t, "assign_existing", job.Operation)
		require.Equal(t, "queued", job.Status)
		require.EqualValues(t, 2, job.Total)
		require.Len(t, job.Items, 2)
		for i, item := range job.Items {
			require.Equal(t, items[i].WorkspaceId, item.WorkspaceId)
			require.Equal(t, items[i].ItemRef, item.ItemRef)
		}
		credentialJobRequest(t, server, tc.other+"/"+submitted.JobId, "", nil, http.StatusNotFound)
	}
	require.Equal(t, 2, db.ModelCredentialJob.Query().CountX(t.Context()))
	require.Equal(t, 4, db.ModelCredentialJobItem.Query().CountX(t.Context()))
}

func TestCredentialAssignmentHTTPRejectsInvalidInputBeforeQueueing(t *testing.T) {
	service, db := newCredentialJobTestService(t)
	server := khttp.NewServer(khttp.RequestDecoder(adminapi.DecodeRequestWithCredentialJobLimit), khttp.Middleware(validate.Validator()))
	adminapi.RegisterModelCredentialServiceHTTPServer(server, service)
	for _, kind := range []string{"model", "tool"} {
		path := "/admin-api/v1/" + kind + "-credential-jobs"
		for _, tc := range []struct {
			name, operation string
			fields          map[string]any
		}{
			{"missing ID", "assign_existing", nil},
			{"inline secret", "assign_existing", map[string]any{"credential_id": uuid.NewString(), "credentials": map[string]string{"api_key": "fixture-secret"}}},
			{"empty credentials", "assign_existing", map[string]any{"credential_id": uuid.NewString(), "credentials": map[string]any{}}},
			{"rename", "assign_existing", map[string]any{"credential_id": uuid.NewString(), "credential_name": "replacement"}},
			{"create", "create_and_assign", map[string]any{"credential_scope": "provider"}},
			{"rotate", "rotate", map[string]any{"credential_id": uuid.NewString(), "expected_revision": "2026-12-18T00:00:00Z"}},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				item := map[string]any{"item_ref": "example", "workspace_id": uuid.NewString()}
				maps.Copy(item, tc.fields)
				// Tool creation/rotation must be rejected even with complete model inputs.
				if kind == "tool" && tc.operation != "assign_existing" {
					item["credentials"] = map[string]string{"api_key": "fixture-secret"}
				}
				payload := map[string]any{"operation": tc.operation, "plugin_id": "school/plugin", "plugin_version": "1.2.3", "items": []any{item}}
				raw := credentialJobRequest(t, server, path, uuid.NewString(), payload, http.StatusBadRequest)
				require.NotContains(t, string(raw), "fixture-secret")
			})
		}
	}
	require.Zero(t, db.ModelCredentialJob.Query().CountX(t.Context()))
	require.Zero(t, db.ModelCredentialJobItem.Query().CountX(t.Context()))
}
