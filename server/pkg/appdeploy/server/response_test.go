package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
)

type deferredHeaderWriter struct {
	code int
	http.ResponseWriter
}

func (w *deferredHeaderWriter) WriteHeader(code int) {
	w.code = code
}

func (w *deferredHeaderWriter) Write(data []byte) (int, error) {
	w.ResponseWriter.WriteHeader(w.code)
	return w.ResponseWriter.Write(data)
}

func (w *deferredHeaderWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func TestResponseEncoder(t *testing.T) {
	tests := []struct {
		name       string
		accept     string
		response   any
		wantStatus int
		wantBody   string
	}{
		{
			name:       "created api key",
			response:   &v1.EnvironmentApiKey{Id: "key-id", Type: "app", Token: "app-token", CreatedAt: 1},
			wantStatus: http.StatusCreated,
			wantBody:   `{"id":"key-id","type":"app","token":"app-token","created_at":1}`,
		},
		{
			name:       "deleted api key",
			response:   &v1.DeleteEnvironmentApiKeyResponse{},
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "deleted service api conversation",
			response:   &v1.DeleteServiceAPIConversationResponse{},
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "ordinary response",
			response:   &v1.EnvironmentSite{Enabled: true, Code: "site-code", AppBaseUrl: "https://example.com", AccessMode: "public"},
			wantStatus: http.StatusOK,
			wantBody:   `{"enabled":true,"code":"site-code","app_base_url":"https://example.com","access_mode":"public"}`,
		},
		{
			name:       "empty trigger list",
			accept:     "application/protojson",
			response:   &v1.ListEnvironmentTriggersResponse{Data: []*v1.EnvironmentTrigger{}},
			wantStatus: http.StatusOK,
			wantBody:   `{"data":[]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.accept != "" {
				request.Header.Set("Accept", tt.accept)
			}

			require.NoError(t, ResponseEncoder(recorder, request, tt.response))
			assert.Equal(t, tt.wantStatus, recorder.Code)
			if tt.wantBody == "" {
				assert.Empty(t, recorder.Body.String())
			} else {
				assert.JSONEq(t, tt.wantBody, recorder.Body.String())
			}
		})
	}
}

func TestResponseEncoderFlushesNoContentThroughDeferredWriter(t *testing.T) {
	recorder := httptest.NewRecorder()
	writer := &deferredHeaderWriter{
		code:           http.StatusOK,
		ResponseWriter: recorder,
	}

	err := ResponseEncoder(
		writer,
		httptest.NewRequest(http.MethodDelete, "/", nil),
		&v1.DeleteEnvironmentApiKeyResponse{},
	)

	require.NoError(t, err)
	assert.Equal(t, http.StatusNoContent, recorder.Code)
	assert.Empty(t, recorder.Body.String())
}
