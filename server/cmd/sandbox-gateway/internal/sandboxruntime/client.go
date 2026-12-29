// Package sandboxruntime calls the runtime's native archive endpoints.
package sandboxruntime

import (
	"context"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/sandboxpod"
)

const (
	DefaultMaxSaveBytes = 64 << 20

	maxReplyBytes = 4096

	headerAuthorization = "Authorization"
	bearerPrefix        = "Bearer "

	dialTimeout = 5 * time.Second
)

// Client transfers Home Snapshots and cold archives directly to and from Pods.
type Client interface {
	SaveSnapshot(ctx context.Context, podHost string) (*SaveSnapshotResult, error)
	RestoreSnapshot(ctx context.Context, podHost string, archive io.Reader) (*RestoreSnapshotResult, error)
	SaveStateStream(ctx context.Context, podHost string, maxBytes int64, dst io.Writer) (*SaveStateMeta, error)
	RestoreStateStream(ctx context.Context, podHost string, src io.Reader) (*RestoreSnapshotResult, error)
}

// Options configures a Client with shared connection settings.
type Options struct {
	Port         int32
	AuthToken    string
	MaxSaveBytes int64
	// Excludes are gitignore patterns sent with every save. The runtime keeps
	// its own mandatory excludes on top of these.
	Excludes  []string
	Transport http.RoundTripper
}

type client struct {
	port         int32
	authToken    string
	maxSaveBytes int64
	excludes     []string
	http         *http.Client
}

// New builds a client with the gateway's runtime settings.
func New(opts Options) Client {
	port := opts.Port
	if port <= 0 {
		port = sandboxpod.DefaultRuntimePort
	}
	maxSaveBytes := opts.MaxSaveBytes
	if maxSaveBytes <= 0 {
		maxSaveBytes = DefaultMaxSaveBytes
	}
	transport := opts.Transport
	if transport == nil {
		transport = &http.Transport{
			DialContext: (&net.Dialer{Timeout: dialTimeout}).DialContext,
		}
	}
	return &client{
		port:         port,
		authToken:    opts.AuthToken,
		maxSaveBytes: maxSaveBytes,
		excludes:     opts.Excludes,
		http: &http.Client{
			Transport: transport,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c *client) post(ctx context.Context, path, podHost string, body io.Reader) (*http.Request, error) {
	url := "http://" + net.JoinHostPort(podHost, strconv.Itoa(int(c.port))) + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		return nil, newError(podHost, ErrUnreachable, err.Error())
	}
	if c.authToken != "" {
		req.Header.Set(headerAuthorization, bearerPrefix+c.authToken)
	}
	return req, nil
}

func (c *client) do(req *http.Request, podHost string) (*http.Response, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, newError(podHost, ErrUnreachable, err.Error())
	}
	if resp.StatusCode != http.StatusOK {
		defer func() { _ = resp.Body.Close() }()
		return nil, errorFromResponse(resp, podHost)
	}
	return resp, nil
}
