package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/difyapi"
)

func TestServiceAPIErrorEncoder(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		err        error
		wantStatus int
		wantCode   string
		wantAuth   string
	}{
		{
			name: "invalid argument", method: http.MethodGet, path: "/v1/conversations",
			err:        errors.BadRequest(v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(), "invalid id"),
			wantStatus: http.StatusBadRequest, wantCode: "invalid_param",
		},
		{
			name: "validation", method: http.MethodPut, path: "/v1/conversations/conversation/variables/variable",
			err:        errors.BadRequest("VALIDATOR", "value is required"),
			wantStatus: http.StatusBadRequest, wantCode: "invalid_param",
		},
		{
			name: "decode", method: http.MethodPost, path: "/v1/conversations/conversation/name",
			err:        errors.BadRequest("CODEC", "invalid json"),
			wantStatus: http.StatusBadRequest, wantCode: "invalid_param",
		},
		{
			name: "explicit bad request", method: http.MethodPost, path: "/v1/conversations/conversation/name",
			err:        errors.BadRequest("bad_request", "name is required"),
			wantStatus: http.StatusBadRequest, wantCode: "bad_request",
		},
		{
			name: "unauthorized", method: http.MethodGet, path: "/v1/messages",
			err:        errors.Unauthorized("unauthorized", "Access token is invalid"),
			wantStatus: http.StatusUnauthorized, wantCode: "unauthorized", wantAuth: `Bearer realm="api"`,
		},
		{
			name: "not found", method: http.MethodDelete, path: "/v1/conversations/conversation",
			err:        errors.NotFound("not_found", "Conversation Not Exists."),
			wantStatus: http.StatusNotFound, wantCode: "not_found",
		},
		{
			name: "file not found", method: http.MethodGet, path: "/v1/files/file/preview",
			err:        errors.NotFound("file_not_found", "The requested file was not found."),
			wantStatus: http.StatusNotFound, wantCode: "file_not_found",
		},
		{
			name: "internal", method: http.MethodGet, path: "/v1/conversations/conversation/variables",
			err:        errors.InternalServer(v1.ErrorReason_APPDEPLOY_INTERNAL.String(), "internal error"),
			wantStatus: http.StatusInternalServerError, wantCode: "internal_server_error",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			request := httptest.NewRequest(test.method, test.path, nil)
			ServiceAPIErrorEncoder(nil)(response, request, test.err)

			require.Equal(t, test.wantStatus, response.Code)
			require.Equal(t, "application/json; charset=utf-8", response.Header().Get("Content-Type"))
			require.Equal(t, test.wantAuth, response.Header().Get("WWW-Authenticate"))
			var body difyapi.Error
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
			require.Equal(t, difyapi.Error{
				Status: test.wantStatus, Code: test.wantCode, Message: errors.FromError(test.err).Message,
			}, body)
		})
	}
}

func TestServiceAPIErrorEncoderDelegatesOtherRoutes(t *testing.T) {
	called := false
	encoder := ServiceAPIErrorEncoder(func(http.ResponseWriter, *http.Request, error) {
		called = true
	})

	encoder(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/v1/parameters", nil), errors.New(500, "other", "other"))

	require.True(t, called)
}

func TestIsServiceAPIRequestMatchesOnlyDeclaredEndpoints(t *testing.T) {
	for _, endpoint := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/v1/conversations"},
		{http.MethodDelete, "/v1/conversations/conversation"},
		{http.MethodPost, "/v1/conversations/conversation/name"},
		{http.MethodGet, "/v1/messages"},
		{http.MethodGet, "/v1/conversations/conversation/variables"},
		{http.MethodPut, "/v1/conversations/conversation/variables/variable"},
		{http.MethodGet, "/v1/files/file/preview"},
	} {
		require.True(t, isServiceAPIRequest(endpoint.method, endpoint.path), "%s %s", endpoint.method, endpoint.path)
	}

	for _, endpoint := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/v1/conversations"},
		{http.MethodGet, "/v1/conversations/conversation"},
		{http.MethodGet, "/v1/conversations/conversation/name"},
		{http.MethodGet, "/v1/conversations//variables"},
		{http.MethodGet, "/v1/files/file/content"},
		{http.MethodGet, "/v1/parameters"},
		{http.MethodGet, "/console/api/enterprise/app-deploy/environments"},
	} {
		require.False(t, isServiceAPIRequest(endpoint.method, endpoint.path), "%s %s", endpoint.method, endpoint.path)
	}
}
