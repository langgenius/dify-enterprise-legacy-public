package resourcegroup

import (
	"net/http"
	"net/http/httptest"
	"testing"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
)

const testUUID = "550e8400-e29b-41d4-a716-446655440000"

func TestExtractIdentityRequiresPostForExecutionRoutes(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/chat-messages", nil)
	req.Header.Set("Authorization", "Bearer token-123")
	if _, ok := ExtractIdentity(req); ok {
		t.Fatal("ExtractIdentity() matched GET request, want POST-only execution guard")
	}
}

func TestExtractIdentityMatchesConsoleTaskAndNodeExecutionRoutes(t *testing.T) {
	for _, requestPath := range []string{
		"/console/api/apps/" + testUUID + "/workflow-runs/tasks/task-123/stop",
		"/console/api/apps/" + testUUID + "/workflows/draft/nodes/node-abc/run",
	} {
		req := httptest.NewRequest(http.MethodPost, requestPath, nil)
		identity, ok := ExtractIdentity(req)
		if !ok {
			t.Fatalf("ExtractIdentity() missed console execution path %q", requestPath)
		}
		if identity.Type != v1.IdentityType_IDENTITY_TYPE_APP_ID || identity.Value != testUUID {
			t.Fatalf("ExtractIdentity() = %+v, want app id %q", identity, testUUID)
		}
	}
}

func TestExtractIdentityMatchesWorkflowTaskExecutionRoutes(t *testing.T) {
	serviceReq := httptest.NewRequest(http.MethodPost, "/v1/workflows/tasks/task-123/stop", nil)
	serviceReq.Header.Set("Authorization", "Bearer token-123")
	identity, ok := ExtractIdentity(serviceReq)
	if !ok {
		t.Fatal("ExtractIdentity() missed v1 workflow task route")
	}
	if identity.Type != v1.IdentityType_IDENTITY_TYPE_TOKEN || identity.Value != "token-123" {
		t.Fatalf("ExtractIdentity() = %+v, want bearer token identity", identity)
	}

	webReq := httptest.NewRequest(http.MethodPost, "/api/workflows/tasks/task-123/stop", nil)
	webReq.Header.Set("X-App-Code", "app-code-123")
	identity, ok = ExtractIdentity(webReq)
	if !ok {
		t.Fatal("ExtractIdentity() missed api workflow task route")
	}
	if identity.Type != v1.IdentityType_IDENTITY_TYPE_APP_CODE || identity.Value != "app-code-123" {
		t.Fatalf("ExtractIdentity() = %+v, want app code identity", identity)
	}
}
