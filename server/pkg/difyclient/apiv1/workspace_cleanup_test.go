package apiv1

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
	"github.com/stretchr/testify/require"
)

const cleanupTestWorkspaceID = "0dd1d570-cf7b-4bab-9c7f-84ebe6c36985"

func TestCleanupResources(t *testing.T) {
	for _, tc := range []struct {
		name     string
		statuses []int
		wantErr  bool
	}{
		{"accepted", []int{202}, false},
		{"retry unavailable", []int{503, 202}, false},
		{"retry exhausted", []int{504, 504, 504}, true},
		{"unauthorized", []int{401}, true},
		{"not found", []int{404}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodDelete || r.URL.Path != "/inner/api/enterprise/workspace/"+cleanupTestWorkspaceID+"/resources" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				if r.Header.Get("X-Inner-Api-Key") != "key" {
					t.Error("missing API key")
				}
				call := int(calls.Add(1)) - 1
				if call >= len(tc.statuses) {
					t.Error("extra retry")
					w.WriteHeader(500)
					return
				}
				w.WriteHeader(tc.statuses[call])
				_, _ = io.WriteString(w, `{"message":"test response"}`)
			}))
			defer server.Close()
			httpClient, err := utils.NewClient(server.URL, time.Nanosecond, map[string]string{"X-Inner-Api-Key": "key"})
			require.NoError(t, err)
			client := &WorkspaceV1Client{Client: httpClient}
			err = client.CleanupResources(t.Context(), cleanupTestWorkspaceID)
			require.Equal(t, tc.wantErr, err != nil, "error: %v", err)
			require.Equal(t, int32(len(tc.statuses)), calls.Load())
		})
	}
}

func TestCleanupResourcesCancellationDuringBackoff(t *testing.T) {
	var calls atomic.Int32
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		time.AfterFunc(100*time.Millisecond, cancel)
	}))
	defer server.Close()
	httpClient, err := utils.NewClient(server.URL, time.Second, nil)
	require.NoError(t, err)
	client := &WorkspaceV1Client{Client: httpClient}
	require.ErrorIs(t, client.CleanupResources(ctx, cleanupTestWorkspaceID), context.Canceled)
	require.Equal(t, int32(1), calls.Load())
}

func TestCleanupResourcesInvalidID(t *testing.T) {
	client := &WorkspaceV1Client{}
	require.Error(t, client.CleanupResources(t.Context(), "../workspace"))
}

func TestCleanupResourcesRetryPolicy(t *testing.T) {
	for _, tc := range []struct {
		err   error
		retry bool
	}{
		{&utils.HTTPError{StatusCode: 408}, true},
		{&utils.HTTPError{StatusCode: 429}, true},
		{&utils.HTTPError{StatusCode: 500}, true},
		{&utils.HTTPError{StatusCode: 403}, false},
		{&net.DNSError{IsTimeout: true}, true},
		{&net.OpError{Op: "dial", Err: errors.New("connection refused")}, true},
		{io.EOF, true},
		{errors.New("invalid request"), false},
	} {
		require.Equal(t, tc.retry, retryWorkspaceCleanup(tc.err), "%v", tc.err)
	}
}
