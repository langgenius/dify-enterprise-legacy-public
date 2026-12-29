package humaninput

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/stretchr/testify/require"
)

func TestHumanInputClientSafeFailures(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		wantError  string
	}{
		{"known conflict", `{"code":"provider_configuration_updated","message":"secret-value"}`, 409, "status=409, code=provider_configuration_updated"},
		{"unknown code", `{"code":"new_upstream_code","message":"secret-value"}`, 500, "status=500, code=new_upstream_code"},
		{"non JSON error", `secret-value`, 503, "status=503)"},
		{"malformed JSON", `{"secret-value":`, 200, "unexpected end of JSON input"},
		{"unexpected success status", `{}`, http.StatusCreated, "status=201)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			_, err := newTestClient(t, server, time.Second, "").CreateChannel(context.Background(), ChannelCommand{})
			require.ErrorContains(t, err, tc.wantError)
			require.NotContains(t, err.Error(), "secret-value")
			require.Equal(t, 1, calls)
		})
	}
}
func TestHumanInputClientAllowsNullSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `null`)
	}))
	t.Cleanup(server.Close)

	response, err := newTestClient(t, server, time.Second, "").ListChannels(context.Background())
	require.NoError(t, err)
	require.Nil(t, response)
}

func TestHumanInputClientNoMutationRetries(t *testing.T) {
	var calls atomic.Int32
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		entered <- struct{}{}
		<-release
	}))
	defer server.Close()
	defer close(release)
	_, err := newTestClient(t, server, 50*time.Millisecond, "").CreateSyncRun(context.Background(), CreateSyncCommand{StartedBySysUserID: "actor"})
	var failure *url.Error
	require.ErrorAs(t, err, &failure)
	require.True(t, failure.Timeout())
	require.Equal(t, int32(1), calls.Load())
	require.Len(t, entered, 1)
}
func TestHumanInputClientCancellationAndNoRedirect(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Redirect(w, r, "/destination", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client := newTestClient(t, server, time.Second, "")
	_, err := client.DeleteBinding(context.Background(), "contact")
	require.Error(t, err)
	require.Equal(t, 1, calls)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = client.ListChannels(ctx)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, calls)
	server.Close()
	_, err = client.CreateSyncRun(context.Background(), CreateSyncCommand{StartedBySysUserID: "actor"})
	var failure *url.Error
	require.ErrorAs(t, err, &failure)
	require.Equal(t, 1, calls)
}
func TestHumanInputClientOpaqueVersion(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "key", r.Header.Get("X-Inner-Api-Key"))
		require.Equal(t, []string{"opaque+/=&"}, r.URL.Query()["expected_config_version"])
		require.Equal(t, "test", r.URL.Query().Get("upstream"))
		require.Equal(t, http.MethodDelete, r.Method)
		require.Equal(t, BasePath+"/channels/channel", r.URL.Path)
		_, _ = fmt.Fprint(w, `{"channel_id":"channel"}`)
	}))
	defer server.Close()
	httpClient := server.Client()
	httpClient.Timeout = time.Second
	client, err := NewClient(httpClient, server.URL+"?expected_config_version=stale&upstream=test", "key")
	require.NoError(t, err)
	_, err = client.DeleteChannel(context.Background(), "channel", "opaque+/=&")
	require.NoError(t, err)
}
func TestHumanInputClientResponseBodyLimit(t *testing.T) {
	const limit = 8 << 20
	const response = `{"channels":[]}`
	for _, tc := range []struct {
		name string
		size int
	}{
		{"at limit", limit},
		{"over limit", limit + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = fmt.Fprint(w, response+strings.Repeat(" ", tc.size-len(response)))
			}))
			t.Cleanup(server.Close)

			channels, err := newTestClient(t, server, 5*time.Second, "").ListChannels(context.Background())
			if tc.size > limit {
				require.ErrorIs(t, err, resty.ErrResponseBodyTooLarge)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, channels)
			require.Empty(t, channels.Channels)
		})
	}
}

func TestHumanInputClientRejectsCredentialValuesInReadModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"credentials":{"provider":"slack","client_secret":"secret-value"}}`)
	}))
	defer server.Close()
	_, err := newTestClient(t, server, time.Second, "").GetChannel(context.Background(), "channel")
	require.True(t, errors.Is(err, ErrInvalidResponse))
	require.NotContains(t, err.Error(), "secret-value")
}
func TestHumanInputClientRejectsPathTraversal(t *testing.T) {
	client, err := NewClient(http.DefaultClient, "http://unused.invalid", "")
	require.NoError(t, err)
	for _, id := range []ChannelId{"..", "../contacts", "x?bad=1", "%2e%2e", "/etc", ""} {
		_, err := client.GetChannel(context.Background(), id)
		var failure *Error
		require.ErrorAs(t, err, &failure)
		require.Equal(t, 400, failure.Status)
	}
}

func newTestClient(t *testing.T, server *httptest.Server, timeout time.Duration, apiKey string) *Client {
	t.Helper()
	httpClient := server.Client()
	httpClient.Timeout = timeout
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client, err := NewClient(httpClient, server.URL, apiKey)
	require.NoError(t, err)
	return client
}
