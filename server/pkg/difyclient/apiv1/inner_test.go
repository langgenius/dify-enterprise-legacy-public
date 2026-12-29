package apiv1_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/difyclient/apiv1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
)

// recordedRequest captures what the fake Dify received so assertions can run
// outside the HTTP handler goroutine.
type recordedRequest struct {
	header http.Header
	path   string
	query  string
	body   []byte
}

func (r recordedRequest) jsonBody(t *testing.T) map[string]any {
	t.Helper()
	var payload map[string]any
	require.NoError(t, json.Unmarshal(r.body, &payload))
	return payload
}

func newFakeDify(t *testing.T, status int, response string) (*utils.Client, *recordedRequest) {
	t.Helper()
	recorded := &recordedRequest{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*recorded = recordedRequest{header: r.Header, path: r.URL.Path, query: r.URL.RawQuery, body: body}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(server.Close)
	return newClient(t, server.URL, map[string]string{"X-Inner-Api-Key": "inner-key"}), recorded
}

func newClient(t *testing.T, endpoint string, headers map[string]string) *utils.Client {
	t.Helper()
	client, err := utils.NewClient(endpoint, time.Second, headers)
	require.NoError(t, err)
	return client
}

func TestJoinMemberSendsInnerAPIRequest(t *testing.T) {
	client, recorded := newFakeDify(t, http.StatusOK, `{"message":"ok"}`)

	err := (&apiv1.WorkspaceV1Client{Client: client}).JoinMember(t.Context(), gen.WorkspaceMemberPayload{
		WorkspaceId: "ws-1",
		AccountId:   "acc-1",
		Email:       "a@example.com",
		Role:        new("admin"),
	})

	require.NoError(t, err)
	require.Equal(t, "/inner/api/enterprise/workspace/member", recorded.path)
	require.Equal(t, "inner-key", recorded.header.Get("X-Inner-Api-Key"))
	require.Equal(t, "application/json", recorded.header.Get("Content-Type"))
	require.Equal(t, map[string]any{
		"workspace_id": "ws-1",
		"account_id":   "acc-1",
		"email":        "a@example.com",
		"role":         "admin",
	}, recorded.jsonBody(t))
}

func TestJoinMemberSurfacesHTTPError(t *testing.T) {
	client, _ := newFakeDify(t, http.StatusNotFound, `{"code":"account_not_found","message":"missing"}`)

	err := (&apiv1.WorkspaceV1Client{Client: client}).JoinMember(t.Context(), gen.WorkspaceMemberPayload{WorkspaceId: "ws-1"})

	var httpErr *utils.HTTPError
	require.ErrorAs(t, err, &httpErr)
	require.Equal(t, http.StatusNotFound, httpErr.StatusCode)
	require.Equal(t, "account_not_found", httpErr.Code)
	require.Equal(t, "missing", httpErr.Message)
}

func TestResolveCredentialsNonJSONBodyIsNotLeakedInError(t *testing.T) {
	const secret = "sk-plaintext-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(`{"credentials":[{"values":{"api_key":"` + secret + `"}}]}`))
	}))
	t.Cleanup(server.Close)
	client := newClient(t, server.URL, nil)

	_, err := (&apiv1.RuntimeCredentialsV1Client{Client: client}).ResolveCredentials(t.Context(), gen.InnerRuntimeCredentialsResolvePayload{})

	require.Error(t, err)
	require.Contains(t, err.Error(), "200")
	require.Contains(t, err.Error(), "text/plain")
	require.NotContains(t, err.Error(), secret)
}

func TestExportDSLSendsQueryAndDecodesBody(t *testing.T) {
	workflowID := uuid.MustParse("3b91d0ae-2f5c-4a1e-9d7b-8c6e5f4a3b2d")
	client, recorded := newFakeDify(t, http.StatusOK, `{"data":"app: {}"}`)

	resp, err := (&apiv1.AppDSLV1Client{Client: client}).Export(t.Context(), "app-1", &gen.EnterpriseAppDslExportParams{
		WorkflowId:    &workflowID,
		IncludeSecret: new(true),
	})

	require.NoError(t, err)
	require.Equal(t, "/inner/api/enterprise/apps/app-1/dsl", recorded.path)
	require.Equal(t, "include_secret=true&workflow_id="+workflowID.String(), recorded.query)
	require.Equal(t, "app: {}", resp.Data)
}

func TestExportDSLOmitsDefaultQuery(t *testing.T) {
	client, recorded := newFakeDify(t, http.StatusOK, `{"data":""}`)

	_, err := (&apiv1.AppDSLV1Client{Client: client}).Export(t.Context(), "app-1", &gen.EnterpriseAppDslExportParams{})

	require.NoError(t, err)
	require.Empty(t, recorded.query)
}

func TestImportDSLDecodesBusinessErrorBody(t *testing.T) {
	client, recorded := newFakeDify(t, http.StatusBadRequest, `{"id":"imp-1","status":"failed","error":"bad dsl"}`)

	resp, err := (&apiv1.AppDSLV1Client{Client: client}).Import(t.Context(), "ws-1", gen.InnerAppDSLImportPayload{
		YamlContent:  "x",
		CreatorEmail: "a@example.com",
	})

	require.NoError(t, err)
	require.Equal(t, "/inner/api/enterprise/workspaces/ws-1/dsl/import", recorded.path)
	require.Equal(t, map[string]any{"yaml_content": "x", "creator_email": "a@example.com"}, recorded.jsonBody(t))
	require.Equal(t, &gen.Import{Id: "imp-1", Status: gen.ImportStatus("failed"), Error: new("bad dsl")}, resp)
}
