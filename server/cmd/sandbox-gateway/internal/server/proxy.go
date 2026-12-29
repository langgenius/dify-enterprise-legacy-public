package server

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"

	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/biz"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/sandboxpod"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway-conf/v1"
)

const (
	headerSandboxID   = "X-Sandbox-ID"
	headerSandboxPort = "X-Sandbox-Port"
	// Same value as middleware.headerInnerAPIKey; duplicated here because the
	// middleware const is unexported and the proxy operates as a raw
	// http.Handler outside the Kratos middleware chain.
	proxyHeaderInnerAPIKey = "X-Inner-Api-Key"

	proxyPrefix = "/proxy"
	touchPeriod = 5 * time.Second
)

type proxyErrorResponse struct {
	Reason    string `json:"reason"`
	SubReason string `json:"sub_reason,omitempty"`
	Message   string `json:"message"`
}

func writeProxyJSONError(w http.ResponseWriter, status int, reason, subReason, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(proxyErrorResponse{
		Reason:    reason,
		SubReason: subReason,
		Message:   message,
	})
}

// ProxyRouter is a raw HTTP reverse proxy that forwards requests to sandbox
// runtime pods. The target pod is resolved or restored using the
// X-Sandbox-ID request header, and the upstream port defaults to the
// configured shellctl port (5004 by default) unless X-Sandbox-Port overrides
// it.
type ProxyRouter struct {
	discoverer       sandboxpod.Resolver
	secretKey        string
	runtimePort      int
	runtimeAuthToken string
	logger           *slog.Logger
}

// NewProxyRouter creates a ProxyRouter wired to the sandbox lifecycle.
func NewProxyRouter(uc *biz.SandboxUsecase, c *conf.Server, logger *slog.Logger) *ProxyRouter {
	runtime := c.SandboxGateway.GetRuntime()
	return &ProxyRouter{
		discoverer:       uc,
		secretKey:        c.SandboxGateway.InnerApiSecretKey,
		runtimePort:      int(runtime.GetPort()),
		runtimeAuthToken: runtime.GetAuthToken(),
		logger:           logger,
	}
}

// RegisterRoutes mounts the reverse-proxy handler under /proxy/ on the given
// Kratos HTTP server. All HTTP methods are forwarded transparently.
func (p *ProxyRouter) RegisterRoutes(srv *kratoshttp.Server) {
	srv.HandlePrefix("/proxy/", p)
}

// ServeHTTP implements http.Handler for the reverse proxy.
func (p *ProxyRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Inner API key authentication.
	key := r.Header.Get(proxyHeaderInnerAPIKey)
	if key == "" || key != p.secretKey {
		writeProxyJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "", "invalid or missing inner api key")
		return
	}

	sandboxID := r.Header.Get(headerSandboxID)
	if sandboxID == "" {
		writeProxyJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "", "missing X-Sandbox-ID header")
		return
	}

	runtimePort := p.runtimePort
	if runtimePort <= 0 {
		runtimePort = sandboxpod.DefaultRuntimePort
	}
	port := runtimePort
	if portHeader := r.Header.Get(headerSandboxPort); portHeader != "" {
		var err error
		port, err = strconv.Atoi(portHeader)
		if err != nil || port < 1 || port > 65535 {
			writeProxyJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "", "invalid X-Sandbox-Port header")
			return
		}
	}

	// Strip the /proxy prefix from the forwarded path. HandlePrefix may or
	// may not strip it, so TrimPrefix handles both cases safely.
	forwardPath := strings.TrimPrefix(r.URL.Path, proxyPrefix)
	if !strings.HasPrefix(forwardPath, "/") {
		forwardPath = "/" + forwardPath
	}
	if port == runtimePort && strings.HasPrefix(path.Clean(forwardPath), "/v1/state/") {
		writeProxyJSONError(w, http.StatusForbidden, "FORBIDDEN", "", "state transfer is reserved for the gateway")
		return
	}

	pod, err := p.discoverer.EnsureAwake(r.Context(), sandboxID)
	if err != nil {
		subReason := biz.SandboxUnavailableSubReason(err)
		p.logger.Warn("proxy: failed to resolve sandbox",
			"sandbox_id", sandboxID, "sub_reason", subReason, "error", err)
		if biz.IsSandboxNotFound(err) {
			writeProxyJSONError(w, http.StatusNotFound, "NOT_FOUND", "", "sandbox not found")
		} else {
			writeProxyJSONError(w, http.StatusServiceUnavailable, "SANDBOX_UNAVAILABLE", subReason, "sandbox is temporarily unavailable")
		}
		return
	}

	target := &url.URL{
		Scheme: "http",
		Host:   net.JoinHostPort(pod.Host, strconv.Itoa(port)),
	}

	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			req := pr.Out
			req.URL.Scheme = target.Scheme
			req.URL.Host = target.Host
			req.URL.Path = forwardPath
			req.URL.RawQuery = pr.In.URL.RawQuery
			req.Host = target.Host
			// Remove gateway-specific headers before forwarding.
			req.Header.Del(headerSandboxID)
			req.Header.Del(headerSandboxPort)
			req.Header.Del(proxyHeaderInnerAPIKey)
			pr.SetXForwarded()
			// Only send the runtime credential to the shellctl listener, after hop-by-hop headers are stripped.
			if port == runtimePort && p.runtimeAuthToken != "" {
				req.Header.Set("Authorization", "Bearer "+p.runtimeAuthToken)
			}
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			p.logger.Error("proxy: upstream error",
				"sandbox_id", sandboxID,
				"target", target.String(),
				"error", err,
			)
			writeProxyJSONError(w, http.StatusBadGateway, "BAD_GATEWAY", "", fmt.Sprintf("upstream error: %s", err.Error()))
		},
	}

	if pod.KeepAlive != nil {
		defer pod.KeepAlive(r.Context(), touchPeriod)()
	}
	proxy.ServeHTTP(w, r)
}
