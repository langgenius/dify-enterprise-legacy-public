package util_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/enterprise/util"
	"github.com/stretchr/testify/assert"
)

func TestGetSignedLicenseFromServer(t *testing.T) {
	tests := []struct {
		name           string
		serverResponse func(w http.ResponseWriter, r *http.Request)
		wantErr        bool
		wantErrMsg     string
		wantBody       []byte
	}{
		{
			name: "success",
			serverResponse: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				w.Write([]byte("test license"))
			},
			wantErr:  false,
			wantBody: []byte("test license"),
		},
		{
			name: "internal server error with message",
			serverResponse: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
				resp := util.LicenseServerResp{
					Code:    500,
					Reason:  "error",
					Message: "internal error occurred",
				}
				json.NewEncoder(w).Encode(resp)
			},
			wantErr:    true,
			wantErrMsg: "internal error occurred",
		},
		{
			name: "other error status code",
			serverResponse: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)
			},
			wantErr:    true,
			wantErrMsg: "connect to license server error code: 400",
		},
		{
			name: "invalid json response on error",
			serverResponse: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
				w.Write([]byte("invalid json"))
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(tt.serverResponse))
			defer server.Close()

			body, err := util.GetSignedLicenseFromServer(server.URL, "test-license", "test-cluster")

			if tt.wantErr {
				assert.Error(t, err)
				if tt.wantErrMsg != "" {
					assert.Equal(t, tt.wantErrMsg, err.Error())
				}
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tt.wantBody, body)
			}
		})
	}
}

func TestGetSignedLicenseFromServerInvalidURL(t *testing.T) {
	_, err := util.GetSignedLicenseFromServer("http://invalid\x7f.com", "test", "test")
	assert.Error(t, err)
}
