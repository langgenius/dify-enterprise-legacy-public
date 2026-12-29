package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-kratos/kratos/v3/middleware/validate"
	khttp "github.com/go-kratos/kratos/v3/transport/http"
	adminapi "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	pmv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/service"
	"github.com/langgenius/dify-enterprise/pkg/pluginmanagerclient"
	"github.com/stretchr/testify/require"
)

type acceptedCredentialJobService struct {
	adminapi.UnimplementedModelCredentialServiceServer
}

func (acceptedCredentialJobService) SubmitModelCredentialJob(context.Context, *adminapi.SubmitModelCredentialJobReq) (*adminapi.SubmitModelCredentialJobReply, error) {
	return &adminapi.SubmitModelCredentialJobReply{JobId: "job-accepted", Status: "queued"}, nil
}

func TestModelCredentialJobSubmissionReturnsAccepted(t *testing.T) {
	server := khttp.NewServer(khttp.ResponseEncoder(enterpriseResponseEncoder))
	adminapi.RegisterModelCredentialServiceHTTPServer(server, acceptedCredentialJobService{})
	request := httptest.NewRequest(http.MethodPost, "/admin-api/v1/model-credential-jobs", strings.NewReader("{}"))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	require.Equal(t, http.StatusAccepted, response.Code)
	require.Contains(t, response.Body.String(), "job-accepted")
	require.True(t, NewAdminApiRouterList()(t.Context(), adminapi.OperationModelCredentialServiceSubmitModelCredentialJob))
}

func TestToolCredentialJobSubmissionAndLookup(t *testing.T) {
	const path = "/admin-api/v1/tool-credential-jobs"
	const jobID = "b76d43ec-6c4c-4262-8ba1-d759a31b268f"
	type call struct{ method, path, auth, key, status string }
	calls := make(chan call, 3)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- call{r.Method, r.URL.Path, r.Header.Get(pmv1.InnerAPISecretHeader), r.Header.Get("Idempotency-Key"), r.URL.Query().Get("item_status")}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"job_id":"` + jobID + `","status":"queued"}`))
		} else {
			_, _ = w.Write([]byte(`{"job_id":"` + jobID + `","status":"succeeded"}`))
		}
	}))
	t.Cleanup(backend.Close)
	client, err := pluginmanagerclient.New(pluginmanagerclient.Config{Endpoint: backend.URL, APIKey: "test-key", Timeout: time.Second})
	require.NoError(t, err)
	t.Cleanup(client.Close)
	server := khttp.NewServer(khttp.ResponseEncoder(enterpriseResponseEncoder), khttp.RequestDecoder(adminapi.DecodeRequestWithCredentialJobLimit))
	adminapi.RegisterModelCredentialServiceHTTPServer(server, service.NewAdminModelCredentialService(client))
	for _, op := range []string{adminapi.OperationModelCredentialServiceSubmitToolCredentialJob, adminapi.OperationModelCredentialServiceGetToolCredentialJob} {
		require.True(t, NewAdminApiRouterList()(t.Context(), op))
	}

	submit := func(key string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"operation":"assign_existing","plugin_id":"test/tool","plugin_version":"1.0.0","items":[{"item_ref":"student-1","workspace_id":"aa1e864d-bc0c-44b6-8279-1843381d061e","credential_id":"1198aa57-6b74-4307-98d2-0ca9c29f25cd"}]}`))
		request.Header.Set("Content-Type", "application/json")
		if key != "" {
			request.Header.Set("Idempotency-Key", key)
		}
		response := httptest.NewRecorder()
		server.ServeHTTP(response, request)
		return response
	}
	require.Equal(t, http.StatusBadRequest, submit("").Code)
	require.Empty(t, calls)
	accepted := submit("batch-key")
	require.Equal(t, http.StatusAccepted, accepted.Code, accepted.Body.String())
	require.Contains(t, accepted.Body.String(), jobID)
	require.Len(t, calls, 1)
	require.Equal(t, call{http.MethodPost, path, "test-key", "batch-key", ""}, <-calls)

	response := httptest.NewRecorder()
	server.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path+"/"+jobID+"?item_status=succeeded", nil))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "succeeded")
	require.Len(t, calls, 1)
	require.Equal(t, call{http.MethodGet, path + "/" + jobID, "test-key", "", "succeeded"}, <-calls)
}

func TestListEnterpriseCredentialsForwardsFiltersAndOnlyMetadata(t *testing.T) {
	const path = "/admin-api/v1/credentials"
	const id = "b76d43ec-6c4c-4262-8ba1-d759a31b268f"
	type call struct {
		method, path, auth string
		query              url.Values
	}
	calls := make(chan call, 1)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- call{r.Method, r.URL.Path, r.Header.Get(pmv1.InnerAPISecretHeader), r.URL.Query()}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"credentials":[{"credential_id":"` + id + `","credential_name":"Demo Key","type":"model","plugin_id":"test/model","plugin_version":"1.0.0","credential_scope":"provider","is_shared":true,"workspace_count":2,"api_key":"never-forward"}],"next_cursor":"` + id + `"}`))
	}))
	t.Cleanup(backend.Close)
	client, err := pluginmanagerclient.New(pluginmanagerclient.Config{Endpoint: backend.URL, APIKey: "test-key", Timeout: time.Second})
	require.NoError(t, err)
	t.Cleanup(client.Close)
	server := khttp.NewServer(khttp.Middleware(validate.Validator()), khttp.ResponseEncoder(enterpriseResponseEncoder))
	adminapi.RegisterModelCredentialServiceHTTPServer(server, service.NewAdminModelCredentialService(client))
	require.True(t, NewAdminApiRouterList()(t.Context(), adminapi.OperationModelCredentialServiceListEnterpriseCredentials))

	filters := url.Values{
		"type": {"model"}, "keyword": {"Demo + key"}, "plugin_id": {"test/model"},
		"limit": {"100"}, "cursor": {"aa1e864d-bc0c-44b6-8279-1843381d061e"},
	}
	for _, query := range []url.Values{filters, {}, {"type": {"tool"}}} {
		response := httptest.NewRecorder()
		server.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path+"?"+query.Encode(), nil))
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		require.Len(t, calls, 1)
		require.Equal(t, call{http.MethodGet, path, "test-key", query}, <-calls)
		var body struct {
			Credentials []map[string]any `json:"credentials"`
			NextCursor  string           `json:"next_cursor"`
		}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
		require.Equal(t, id, body.NextCursor)
		require.NotContains(t, response.Body.String(), "never-forward")
		require.Len(t, body.Credentials, 1)
		summary := body.Credentials[0]
		require.Equal(t, id, summary["credential_id"])
		require.Equal(t, "Demo Key", summary["credential_name"])
		require.Equal(t, "provider", summary["credential_scope"])
		require.Equal(t, true, summary["is_shared"])
		require.EqualValues(t, 2, summary["workspace_count"])
	}

	for _, query := range []string{"type=unknown", "cursor=invalid", "limit=-1", "limit=101", "keyword=" + strings.Repeat("a", 256)} {
		response := httptest.NewRecorder()
		server.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path+"?"+query, nil))
		require.Equal(t, http.StatusBadRequest, response.Code, query)
		require.Empty(t, calls)
	}
}
