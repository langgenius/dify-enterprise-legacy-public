package http

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	khttp "github.com/go-kratos/kratos/v3/transport/http"
	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
)

// NewHTTPClientWithHeaders creates and returns a Kratos HTTP client with endpoint, timeout, default headers, and custom options.
// Returns the client, a cleanup func, and error.
// Example usage:
//
//	headers := map[string]string{
//		"Authorization": "Bearer token",
//		"Content-Type": "application/json",
//	}
//	client, cleanup, err := httputil.NewHTTPClientWithHeaders(ctx, "https://api.example.com", 10*time.Second, headers)
//	defer cleanup()
func NewHTTPClientWithHeaders(
	ctx context.Context,
	endpoint string,
	timeout time.Duration,
	defaultHeaders map[string]string,
	opts ...khttp.ClientOption,
) (*khttp.Client, func(), error) {
	slog.Info("[httputil] Connecting to HTTP service", "endpoint", endpoint)

	allOpts := []khttp.ClientOption{
		khttp.WithEndpoint(endpoint),
		khttp.WithTimeout(timeout),
	}

	// Add custom transport with default headers if provided
	if defaultHeaders != nil && len(defaultHeaders) > 0 {
		transport := &headerTransport{
			defaultHeaders: defaultHeaders,
			baseTransport:  http.DefaultTransport,
		}
		allOpts = append(allOpts, khttp.WithTransport(transport))
	}

	allOpts = append(allOpts, opts...)

	client, err := khttp.NewClient(ctx, allOpts...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create HTTP client: %w", err)
	}
	cleanup := func() {
		slog.Info("[httputil] HTTP client cleanup", "endpoint", endpoint)
		_ = client.Close()
	}
	slog.Info("[httputil] Connected to HTTP service", "endpoint", endpoint)
	return client, cleanup, nil
}

// headerTransport wraps the default transport to add default headers to all requests
type headerTransport struct {
	defaultHeaders map[string]string
	baseTransport  http.RoundTripper
}

func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Add default headers to the request
	for key, value := range t.defaultHeaders {
		if req.Header.Get(key) == "" {
			req.Header.Set(key, value)
		}
	}

	// Propagate trace context from request context to outgoing request
	obstrace.SetTraceparentHeader(req.Context(), req.Header)

	return t.baseTransport.RoundTrip(req)
}
