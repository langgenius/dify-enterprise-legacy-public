package v1

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	kerrors "github.com/go-kratos/kratos/v3/errors"
	openapi "github.com/google/gnostic-models/openapiv3"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestCredentialJobBodyLimit(t *testing.T) {
	for _, kind := range []string{"model", "tool"} {
		t.Run(kind, func(t *testing.T) { testCredentialJobBodyLimit(t, kind) })
	}
}

func testCredentialJobBodyLimit(t *testing.T, kind string) {
	const payload = `{"operation":"assign_existing"}`
	for _, tc := range []struct {
		name   string
		size   int
		stream bool
	}{
		{"exact size", MaxModelCredentialJobBodyBytes, false},
		{"oversized known length", MaxModelCredentialJobBodyBytes + 1, false},
		{"oversized streamed body", MaxModelCredentialJobBodyBytes + 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.Repeat(" ", tc.size-len(payload)) + payload
			req := httptest.NewRequest(http.MethodPost, "/admin-api/v1/"+kind+"-credential-jobs", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			if tc.stream {
				req.ContentLength = -1
			}
			var decoded interface{ GetOperation() string } = &SubmitModelCredentialJobReq{}
			if kind == "tool" {
				decoded = &SubmitToolCredentialJobReq{}
			}
			err := DecodeRequestWithCredentialJobLimit(req, decoded)
			if tc.size <= MaxModelCredentialJobBodyBytes {
				require.NoError(t, err)
				require.Equal(t, "assign_existing", decoded.GetOperation())
				return
			}
			require.ErrorIs(t, err, ModelCredentialJobBodyTooLarge())
			require.Equal(t, http.StatusRequestEntityTooLarge, kerrors.Code(err))
		})
	}
}

func TestCredentialJobAssignExistingRequest(t *testing.T) {
	items := []*ModelCredentialJobInput{{
		ItemRef:      "student-1",
		WorkspaceId:  "aa1e864d-bc0c-44b6-8279-1843381d061e",
		CredentialId: "1198aa57-6b74-4307-98d2-0ca9c29f25cd",
	}}
	model := &SubmitModelCredentialJobReq{Operation: "assign_existing", PluginId: "test/model", PluginVersion: "1.0.0", Items: items}
	tool := &SubmitToolCredentialJobReq{Operation: "assign_existing", PluginId: "test/tool", PluginVersion: "1.0.0", Items: []*ToolCredentialJobInput{{
		ItemRef: items[0].ItemRef, WorkspaceId: items[0].WorkspaceId, CredentialId: items[0].CredentialId,
	}}}
	require.NoError(t, model.Validate())
	require.NoError(t, tool.Validate())
	require.NotContains(t, tool.Redact(), items[0].ItemRef)
	for _, op := range []string{"rotate", "create_and_assign", "assign_existing_tool"} {
		tool.Operation = op
		require.Error(t, tool.Validate())
	}
	model.Operation = "assign_existing_tool"
	require.Error(t, model.Validate())
}

func TestModelCredentialScopeValidation(t *testing.T) {
	item := &ModelCredentialJobInput{ItemRef: "student-1", WorkspaceId: "aa1e864d-bc0c-44b6-8279-1843381d061e"}
	for _, scope := range []string{"", "provider", "model"} {
		item.CredentialScope = scope
		require.NoError(t, item.Validate(), scope)
	}
	item.CredentialScope = "tool"
	require.Error(t, item.Validate())
}

func TestToolCredentialJobDecodesLegacyAssignmentFields(t *testing.T) {
	legacy := &SubmitModelCredentialJobReq{
		Operation: "assign_existing",
		Items: []*ModelCredentialJobInput{{
			ItemRef: "student-1", WorkspaceId: "aa1e864d-bc0c-44b6-8279-1843381d061e",
			CredentialId: "1198aa57-6b74-4307-98d2-0ca9c29f25cd", Activate: true,
		}},
	}
	decode := func() (*SubmitToolCredentialJobReq, error) {
		body, err := proto.Marshal(legacy)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/admin-api/v1/tool-credential-jobs", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/proto")
		decoded := &SubmitToolCredentialJobReq{}
		return decoded, DecodeRequestWithCredentialJobLimit(req, decoded)
	}
	decoded, err := decode()
	require.NoError(t, err)
	require.Len(t, decoded.Items, 1)
	require.Equal(t, legacy.Items[0].CredentialId, decoded.Items[0].CredentialId)
	require.Equal(t, legacy.Items[0].WorkspaceId, decoded.Items[0].WorkspaceId)
	require.Equal(t, legacy.Items[0].ItemRef, decoded.Items[0].ItemRef)
	require.True(t, decoded.Items[0].Activate)

	legacy.Items[0].CredentialName = "model-only-field"
	_, err = decode()
	require.Equal(t, http.StatusBadRequest, kerrors.Code(err))
}

func TestCredentialJobOpenAPIContract(t *testing.T) {
	raw, err := os.ReadFile("../openapi.yaml")
	require.NoError(t, err)
	doc, err := openapi.ParseDocument(raw)
	require.NoError(t, err)

	paths := make(map[string]*openapi.PathItem)
	for _, path := range doc.GetPaths().GetPath() {
		paths[path.GetName()] = path.GetValue()
	}
	for _, path := range []string{"/admin-api/v1/model-credential-jobs", "/admin-api/v1/tool-credential-jobs"} {
		post := paths[path].GetPost()
		require.NotNil(t, post, path)
		codes := post.GetResponses().GetResponseOrReference()
		require.Len(t, codes, 1)
		require.Equal(t, "202", codes[0].GetName())
		require.NotNil(t, codes[0].GetValue().GetResponse().GetContent())
		require.Len(t, post.GetParameters(), 1)
		header := post.GetParameters()[0].GetParameter()
		require.Equal(t, "Idempotency-Key", header.GetName())
		require.Equal(t, "header", header.GetIn())
		require.True(t, header.GetRequired())
	}
	require.True(t, hasRequiredWorkspaceID(paths["/admin-api/v1/model-credentials"].GetGet()))

	var tool *openapi.Schema
	for _, schema := range doc.GetComponents().GetSchemas().GetAdditionalProperties() {
		if schema.GetName() == "dify.enterprise.api.adminapi.ToolCredentialJobInput" {
			tool = schema.GetValue().GetSchema()
			break
		}
	}
	require.NotNil(t, tool)
	var fields []string
	for _, prop := range tool.GetProperties().GetAdditionalProperties() {
		fields = append(fields, prop.GetName())
	}
	require.ElementsMatch(t, []string{"item_ref", "workspace_id", "credential_id", "activate"}, fields)
	require.ElementsMatch(t, []string{"item_ref", "workspace_id", "credential_id"}, tool.GetRequired())
}

func hasRequiredWorkspaceID(operation *openapi.Operation) bool {
	for _, entry := range operation.GetParameters() {
		param := entry.GetParameter()
		if param.GetName() == "workspace_id" && param.GetIn() == "query" {
			return param.GetRequired()
		}
	}
	return false
}
