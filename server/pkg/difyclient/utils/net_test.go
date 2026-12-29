package utils

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestWithTimeoutPreservesOriginalClient(t *testing.T) {
	client, err := NewClient("http://localhost", 5*time.Second, map[string]string{"X-Inner-Api-Key": "key"})
	require.NoError(t, err)
	cleanup := client.WithTimeout(15 * time.Second)
	require.Equal(t, 5*time.Second, client.httpClient.Timeout)
	require.Equal(t, 15*time.Second, cleanup.httpClient.Timeout)
	require.Equal(t, client.httpClient.Transport, cleanup.httpClient.Transport)
	require.Equal(t, "key", cleanup.headers["X-Inner-Api-Key"])
}

func TestClientGetReturnsStructuredHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte("{\"code\":\"workflow_version_not_published\",\"message\":\"workflow is draft\",\"status\":422}"))
	}))
	defer server.Close()

	client, err := NewClient(server.URL, time.Second, nil)
	require.NoError(t, err)
	_, err = client.Get(context.Background(), "/", nil)

	var httpErr *HTTPError
	require.ErrorAs(t, err, &httpErr)
	require.Equal(t, http.StatusUnprocessableEntity, httpErr.StatusCode)
	require.Equal(t, "workflow_version_not_published", httpErr.Code)
	require.Equal(t, "workflow is draft", httpErr.Message)
}

func TestClientGetPreservesNonJSONErrorBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
	}))
	defer server.Close()

	client, err := NewClient(server.URL, time.Second, nil)
	require.NoError(t, err)
	_, err = client.Get(context.Background(), "/", nil)

	var httpErr *HTTPError
	require.True(t, errors.As(err, &httpErr))
	require.Equal(t, http.StatusBadGateway, httpErr.StatusCode)
	require.Empty(t, httpErr.Code)
	require.Contains(t, httpErr.Body, "upstream unavailable")
}

func TestNewClientRejectsInvalidEndpoint(t *testing.T) {
	_, err := NewClient("http://[::1", time.Second, nil)
	require.ErrorContains(t, err, "invalid dify endpoint")
}
