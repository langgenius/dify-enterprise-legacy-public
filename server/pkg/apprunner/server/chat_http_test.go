package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
	"github.com/langgenius/dify-enterprise/pkg/difyapi"
)

func newChatHTTPTestHarness(t *testing.T) *workflowHTTPTestHarness {
	t.Helper()
	runner := newTestRunner(t)
	srv := kratoshttp.NewServer()
	route := srv.Route("/")
	route.POST("/v1/chat-messages", runChatMessageHandler(runner, apprunner.ResponseModeBlocking))

	harness := newWorkflowHTTPTestHarness(t)
	harness.server = srv
	return harness
}

func TestChatMessageHandlerValidatesTheTurnBeforeAdmission(t *testing.T) {
	harness := newChatHTTPTestHarness(t)

	for name, tt := range map[string]struct {
		body    string
		message string
	}{
		"missing query": {
			body:    `{"user":"u1","inputs":{}}`,
			message: "query is required",
		},
		"blank query": {
			body:    `{"user":"u1","inputs":{},"query":"   "}`,
			message: "query is required",
		},
		"malformed conversation id": {
			body:    `{"user":"u1","inputs":{},"query":"hi","conversation_id":"not-a-uuid"}`,
			message: "conversation_id is invalid",
		},
		"missing user": {
			body:    `{"query":"hi","inputs":{}}`,
			message: "user is required",
		},
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			harness.server.ServeHTTP(rec, harness.newRequest(http.MethodPost, "/v1/chat-messages", []byte(tt.body)))

			require.Equal(t, http.StatusBadRequest, rec.Code)
			var got difyapi.Error
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
			require.Equal(t, "invalid_param", got.Code)
			require.Equal(t, tt.message, got.Message)
		})
	}
}

func TestChatMessageBodyCarriesTheTurnIntoTheRunRequest(t *testing.T) {
	body := chatMessageBody{
		Query:          "hello",
		ConversationID: "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
		Inputs:         map[string]any{"tone": "warm"},
		User:           "u1",
	}

	fields := body.fields()

	require.Equal(t, &apprunner.ChatRequest{
		Query:          "hello",
		ConversationID: "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
	}, fields.Chat)
	require.Equal(t, map[string]any{"tone": "warm"}, fields.Inputs)
	require.Nil(t, workflowRunBody{User: "u1"}.fields().Chat,
		"a workflow run never opens a conversation")
}

func TestChatMessageParentValidationDependsOnChannel(t *testing.T) {
	for _, webapp := range []bool{true, false} {
		for name, value := range map[string]string{
			"absent": "", "null": "null", "root": `"00000000-0000-0000-0000-000000000000"`,
			"message": `"cccccccc-cccc-4ccc-8ccc-cccccccccccc"`,
			"empty":   `""`, "invalid": `"bad-id"`, "number": "123", "object": `{}`,
		} {
			t.Run(fmt.Sprintf("webapp=%t/%s", webapp, name), func(t *testing.T) {
				harness := newChatHTTPTestHarness(t)
				if webapp {
					harness.identity.InvokeFrom = runtimeidentity.InvokeFromWebApp
					harness.identity.UserID = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
					harness.identity.UserFrom = runtimeidentity.UserFromEndUser
					harness.identity.UserAuthType = runtimeidentity.UserAuthTypePublic
				}
				body := `{"user":"u1","inputs":{},"query":"hi"`
				if value != "" {
					body += `,"parent_message_id":` + value
				}
				body += "}"
				rec := httptest.NewRecorder()
				harness.server.ServeHTTP(rec, harness.newRequest(http.MethodPost, "/v1/chat-messages", []byte(body)))
				invalid := name == "empty" || name == "invalid" || name == "number" || name == "object"
				if webapp && invalid {
					require.Equal(t, http.StatusBadRequest, rec.Code)
					require.Contains(t, rec.Body.String(), "parent_message_id is invalid")
				} else {
					// Valid requests reach the unconfigured runner; Service API ignores the extra field.
					require.Equal(t, http.StatusServiceUnavailable, rec.Code, rec.Body.String())
				}
			})
		}
	}
}
