package humaninput

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestGetChannelRejectsCredentialsFromAnotherProvider(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"summary":{"provider":"slack"},"credentials":{
			"provider":"slack","client_id":"client","client_secret":{"type":"redacted"},
			"signing_secret":{"type":"redacted"},"bot_token":{"type":"redacted"},"app_token":null,
			"app_secret":{"type":"redacted"}
		}}`)
	}))
	t.Cleanup(server.Close)

	_, err := newTestClient(t, server, time.Second, "").GetChannel(context.Background(), "channel")
	require.ErrorIs(t, err, ErrInvalidResponse)
}

func TestGetChannelRejectsMissingConfigurationTag(t *testing.T) {
	for _, body := range []string{`{"summary":{"provider":"slack"},"credentials":null}`, `{"summary":{"provider":"slack"}}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, body)
		}))
		t.Cleanup(server.Close)

		_, err := newTestClient(t, server, time.Second, "").GetChannel(context.Background(), "channel")
		require.ErrorIs(t, err, ErrInvalidResponse, body)
	}
}
