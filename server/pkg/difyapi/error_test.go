package difyapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/difyapi"
)

func TestWriteError(t *testing.T) {
	for name, tt := range map[string]struct {
		status   int
		code     string
		message  string
		wantBody string
	}{
		"carries the status in the body": {
			status:   http.StatusServiceUnavailable,
			code:     "deployment_not_ready",
			message:  "deployment is in progress",
			wantBody: `{"code":"deployment_not_ready","message":"deployment is in progress","status":503}`,
		},
		"escapes a message that would break the envelope": {
			status:   http.StatusBadRequest,
			code:     "invalid_param",
			message:  `he said "no"`,
			wantBody: `{"code":"invalid_param","message":"he said \"no\"","status":400}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()

			require.NoError(t, difyapi.WriteError(rec, tt.status, tt.code, tt.message))

			require.Equal(t, tt.status, rec.Code)
			require.JSONEq(t, tt.wantBody, rec.Body.String())
			require.Equal(t, "application/json; charset=utf-8", rec.Header().Get("Content-Type"))
		})
	}
}

// The challenge names a scheme the caller can actually present, so only the
// bearer-authenticated edges ask for it.
func TestWriteErrorLeavesTheChallengeToTheCaller(t *testing.T) {
	rec := httptest.NewRecorder()

	require.NoError(t, difyapi.WriteError(rec, http.StatusUnauthorized, "unauthorized", "nope"))

	require.Empty(t, rec.Header().Get("WWW-Authenticate"))
}

func TestWriteBearerError(t *testing.T) {
	t.Run("challenges a 401", func(t *testing.T) {
		rec := httptest.NewRecorder()

		require.NoError(t, difyapi.WriteBearerError(rec, http.StatusUnauthorized,
			"unauthorized", "Access token is invalid"))

		require.Equal(t, http.StatusUnauthorized, rec.Code)
		require.Equal(t, `Bearer realm="api"`, rec.Header().Get("WWW-Authenticate"))
		require.JSONEq(t,
			`{"code":"unauthorized","message":"Access token is invalid","status":401}`,
			rec.Body.String())
	})

	t.Run("leaves every other status unchallenged", func(t *testing.T) {
		rec := httptest.NewRecorder()

		require.NoError(t, difyapi.WriteBearerError(rec, http.StatusForbidden, "forbidden", "nope"))

		require.Empty(t, rec.Header().Get("WWW-Authenticate"))
	})
}
