package enterpriseclient

import (
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"time"

	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
)

const enterpriseSecretKeyHeader = "Enterprise-Api-Secret-Key"

// buildTransport constructs the http.RoundTripper chain for the given Config:
//
//	authTransport (injects API key + traceparent)
//	  └─ retryTransport (retries on 5xx/network error, no-op if RetryCount == 0)
//	       └─ http.Transport (keepalive, pool size, optional TLS skip)
func buildTransport(cfg Config) http.RoundTripper {
	var tlsCfg *tls.Config
	if cfg.InsecureSkipVerify {
		tlsCfg = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // intentional dev/test option
	}
	dialer := &net.Dialer{
		KeepAlive: cfg.Keepalive,
	}
	base := &http.Transport{
		DialContext:         dialer.DialContext,
		MaxIdleConns:        cfg.MaxIdleConns,
		MaxIdleConnsPerHost: cfg.MaxIdleConns,
		IdleConnTimeout:     90 * time.Second,
		TLSClientConfig:     tlsCfg,
	}

	var inner http.RoundTripper = base
	if cfg.RetryCount > 0 {
		inner = &retryTransport{
			base:          base,
			retryCount:    cfg.RetryCount,
			retryInterval: cfg.RetryInterval,
		}
	}

	return &authTransport{
		apiKey: cfg.APIKey,
		base:   inner,
	}
}

type authTransport struct {
	apiKey string
	base   http.RoundTripper
}

func (t *authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set(enterpriseSecretKeyHeader, t.apiKey)
	obstrace.SetTraceparentHeader(req.Context(), req.Header)
	return t.base.RoundTrip(req)
}

type retryTransport struct {
	base          http.RoundTripper
	retryCount    int
	retryInterval time.Duration
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Only retry idempotent methods to avoid double-processing side effects.
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		return t.base.RoundTrip(req)
	}
	var (
		resp *http.Response
		err  error
	)
	for i := 0; i <= t.retryCount; i++ {
		if i > 0 {
			time.Sleep(t.retryInterval)
		}
		resp, err = t.base.RoundTrip(req)
		if err == nil && resp.StatusCode < 500 {
			return resp, nil
		}
		// Drain and close the body before retrying so the connection
		// is returned to the pool and not leaked.
		if resp != nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}
	return resp, err
}
