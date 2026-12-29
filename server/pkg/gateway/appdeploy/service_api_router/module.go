package service_api_router

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/gateway/appdeploy/runtimeproxy"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

const headerClientUpstream = apprunnerroute.HeaderClientUpstream

var contextHeaders = []string{
	headerClientUpstream,
	runtimeidentity.Header,
}

const l2LookupTimeout = 100 * time.Millisecond

// Keep Dify-compatible error codes where available.
const (
	codeInvalidParam         = "invalid_param"
	codeFileTooLarge         = "file_too_large"
	codeFileGrantUnavailable = "file_grant_unavailable"
)

const pathFilesUpload = "/v1/files/upload"

const pathChatMessages = "/v1/chat-messages"

const pathConversations = "/v1/conversations"

const pathMessages = "/v1/messages"

const enterpriseTimeout = 500 * time.Millisecond

func init() {
	caddy.RegisterModule(Middleware{})
	httpcaddyfile.RegisterHandlerDirective("dify_appdeploy_service_api_router", parseCaddyfile)
}

type Middleware struct {
	EnterpriseURL string `json:"enterpriseUrl,omitempty"`
	InnerSecret   string `json:"innerSecret,omitempty"`
	RedisDSN      string `json:"redisDsn,omitempty"`
	FileAPIURL    string `json:"fileApiUrl,omitempty"`

	httpClient            *http.Client
	lookupURL             string
	fileGrantURL          string
	enterpriseAPIUpstream string
	fileAPIUpstream       string
	proxy                 *runtimeproxy.Proxy
	redisCli              redis.UniversalClient
	l2Group               *singleflight.Group
}

func (Middleware) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.dify_appdeploy_service_api_router",
		New: func() caddy.Module { return new(Middleware) },
	}
}

func (m *Middleware) Provision(ctx caddy.Context) error {
	repl := caddy.NewReplacer()
	m.EnterpriseURL = repl.ReplaceAll(m.EnterpriseURL, "")
	m.InnerSecret = repl.ReplaceAll(m.InnerSecret, "")
	m.RedisDSN = repl.ReplaceAll(m.RedisDSN, "")
	m.FileAPIURL = repl.ReplaceAll(m.FileAPIURL, "")

	if m.EnterpriseURL == "" {
		return fmt.Errorf("dify_appdeploy_service_api_router: enterprise_url is required")
	}
	if strings.TrimSpace(m.InnerSecret) == "" {
		return fmt.Errorf("dify_appdeploy_service_api_router: inner_secret is required")
	}
	if strings.TrimSpace(m.RedisDSN) == "" {
		return fmt.Errorf("dify_appdeploy_service_api_router: redis_dsn is required")
	}
	if strings.TrimSpace(m.FileAPIURL) == "" {
		return fmt.Errorf("dify_appdeploy_service_api_router: file_api_url is required")
	}

	endpoint, err := url.Parse(m.EnterpriseURL)
	if err != nil {
		return fmt.Errorf("dify_appdeploy_service_api_router: parse enterprise_url: %w", err)
	}
	if endpoint.Scheme != "http" && endpoint.Scheme != "https" {
		return fmt.Errorf("dify_appdeploy_service_api_router: enterprise_url must use http or https")
	}
	if endpoint.Host == "" {
		return fmt.Errorf("dify_appdeploy_service_api_router: enterprise_url host is required")
	}
	fileGrantEndpoint := *endpoint
	m.enterpriseAPIUpstream = endpoint.Host
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + "/inner/api/app-deploy/api-token-route"
	m.lookupURL = endpoint.String()
	fileGrantEndpoint.Path = strings.TrimRight(fileGrantEndpoint.Path, "/") + "/inner/api/app-deploy/service-api-file-grant"
	m.fileGrantURL = fileGrantEndpoint.String()

	fileAPIEndpoint, err := url.Parse(m.FileAPIURL)
	if err != nil {
		return fmt.Errorf("dify_appdeploy_service_api_router: parse file_api_url: %w", err)
	}
	if fileAPIEndpoint.Scheme != "http" && fileAPIEndpoint.Scheme != "https" {
		return fmt.Errorf("dify_appdeploy_service_api_router: file_api_url must use http or https")
	}
	if fileAPIEndpoint.Host == "" {
		return fmt.Errorf("dify_appdeploy_service_api_router: file_api_url host is required")
	}
	m.fileAPIUpstream = fileAPIEndpoint.Host

	redisEndpoint, err := url.Parse(m.RedisDSN)
	if err != nil {
		return fmt.Errorf("dify_appdeploy_service_api_router: parse redis_dsn: %w", err)
	}
	if !strings.HasPrefix(redisEndpoint.Scheme, "redis") {
		return fmt.Errorf("dify_appdeploy_service_api_router: parse redis_dsn: unsupported scheme %q",
			redisEndpoint.Scheme)
	}
	// go-redis fills a missing host in with localhost:6379, so a typo in the DSN
	// silently dials the gateway's own pod instead of failing to start.
	if redisEndpoint.Host == "" {
		return fmt.Errorf("dify_appdeploy_service_api_router: redis_dsn host is required")
	}

	m.httpClient = &http.Client{Timeout: enterpriseTimeout}
	m.l2Group = &singleflight.Group{}

	redisCli, err := redisutil.NewClientFromDSNAuto(m.RedisDSN, false)
	if err != nil {
		return fmt.Errorf("dify_appdeploy_service_api_router: connect to redis: %w", err)
	}

	m.proxy, err = runtimeproxy.New(m.InnerSecret, redisCli)
	if err != nil {
		_ = redisCli.Close()
		return fmt.Errorf("dify_appdeploy_service_api_router: create runtime proxy: %w", err)
	}
	m.redisCli = redisCli

	return nil
}

// Cleanup runs even when Provision returned an error, so it cannot assume
// Provision got as far as dialling Redis.
func (m *Middleware) Cleanup() error {
	if m.redisCli == nil {
		return nil
	}
	return m.redisCli.Close()
}

func (m *Middleware) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	for _, h := range contextHeaders {
		r.Header.Del(h)
	}

	switch classifyRequest(r.URL.Path) {
	case requestTargetEnterprise:
		caddyhttp.SetVar(r.Context(), runtimeproxy.UpstreamVar, m.enterpriseAPIUpstream)
		return next.ServeHTTP(w, r)
	case requestTargetUnsupported:
		return runtimeproxy.WriteError(w, runtimeproxy.Response{
			Status:  http.StatusNotFound,
			Code:    runtimeproxy.CodeNotFound,
			Message: "unsupported appdeploy service api endpoint",
		})
	}

	token := extractBearer(r)
	if token == "" {
		return runtimeproxy.WriteError(w, *invalidAPIToken())
	}
	credentialDigest := m.hashToken(token)
	if taskID, ok := runtimeproxy.StopTaskID(r.URL.Path); ok {
		return m.applyTaskStop(w, r, next, taskID, token, credentialDigest)
	}
	route, denial := m.resolve(r.Context(), token)
	if denial != nil {
		return runtimeproxy.WriteError(w, *denial)
	}
	m.claimRequest(r)
	if r.URL.Path == pathFilesUpload {
		return m.applyFileUpload(w, r, next, route)
	}

	return m.proxy.Forward(w, r, next, runtimeproxy.Request{
		Route:            route,
		InvokeFrom:       runtimeidentity.InvokeFromServiceAPI,
		CredentialDigest: credentialDigest,
		StartsTask:       isRunRequest(r.URL.Path),
	})
}

type requestTarget uint8

const (
	requestTargetUnsupported requestTarget = iota
	requestTargetAppRunner
	requestTargetEnterprise
)

func classifyRequest(path string) requestTarget {
	if serviceAPIEnterprisePath(path) {
		return requestTargetEnterprise
	}
	if serviceAPIAppRunnerPath(path) {
		return requestTargetAppRunner
	}
	return requestTargetUnsupported
}

func serviceAPIEnterprisePath(path string) bool {
	switch {
	case path == pathConversations || path == pathMessages:
		return true
	case conversationPath(path, ""):
		return true
	case conversationPath(path, "/name"):
		return true
	case conversationPath(path, "/variables"):
		return true
	case conversationVariablePath(path):
		return true
	case filePreviewPath(path):
		return true
	default:
		return false
	}
}

func serviceAPIAppRunnerPath(path string) bool {
	if path == "/v1/workflows/run" || path == pathChatMessages || path == pathFilesUpload {
		return true
	}
	_, ok := runtimeproxy.StopTaskID(path)
	return ok
}

func conversationPath(path, suffix string) bool {
	remainder := strings.TrimPrefix(path, pathConversations+"/")
	if remainder == path {
		return false
	}
	if suffix == "" {
		return remainder != "" && !strings.ContainsRune(remainder, '/')
	}
	return strings.HasSuffix(remainder, suffix) &&
		!strings.ContainsRune(strings.TrimSuffix(remainder, suffix), '/') &&
		strings.TrimSuffix(remainder, suffix) != ""
}

func conversationVariablePath(path string) bool {
	remainder := strings.TrimPrefix(path, pathConversations+"/")
	if remainder == path {
		return false
	}
	parts := strings.Split(remainder, "/")
	return len(parts) == 3 && parts[0] != "" && parts[1] == "variables" && parts[2] != ""
}

func filePreviewPath(path string) bool {
	const prefix = "/v1/files/"
	const suffix = "/preview"
	remainder := strings.TrimPrefix(path, prefix)
	return remainder != path && strings.HasSuffix(remainder, suffix) &&
		!strings.ContainsRune(strings.TrimSuffix(remainder, suffix), '/') &&
		strings.TrimSuffix(remainder, suffix) != ""
}

// claimRequest drops the credentials the caller sent us. Everything past this
// point is authorized by a runtime identity we sign ourselves, and forwarding
// the originals would offer the runner a second, unverified way in.
func (m *Middleware) claimRequest(r *http.Request) {
	r.Header.Del("Authorization")
	r.Header.Del("Cookie")
	r.Header.Del("X-CSRF-Token")
}

func (m *Middleware) applyTaskStop(
	w http.ResponseWriter,
	r *http.Request,
	next caddyhttp.Handler,
	taskID string,
	token string,
	credentialDigest string,
) error {
	session, denial := m.proxy.ResolveStop(
		r.Context(), taskID, runtimeidentity.InvokeFromServiceAPI, credentialDigest)
	if denial != nil {
		if denial.Unroutable() {
			return m.applyUnroutedTaskStop(w, r, token)
		}
		return runtimeproxy.WriteError(w, *denial)
	}
	m.claimRequest(r)
	session.Apply(r)
	return next.ServeHTTP(w, r)
}

// applyUnroutedTaskStop mirrors Dify's idempotent response after authenticating the caller.
func (m *Middleware) applyUnroutedTaskStop(
	w http.ResponseWriter,
	r *http.Request,
	token string,
) error {
	_, denial := m.resolve(r.Context(), token)
	if denial != nil {
		return runtimeproxy.WriteError(w, *denial)
	}
	return runtimeproxy.WriteTaskStopped(w)
}

func isRunRequest(path string) bool {
	return path == "/v1/workflows/run" || path == pathChatMessages
}

func extractBearer(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if auth == "" {
		return ""
	}
	i := strings.IndexByte(auth, ' ')
	if i <= 0 {
		return ""
	}
	if !strings.EqualFold(auth[:i], "Bearer") {
		return ""
	}
	token := strings.TrimLeft(auth[i+1:], " \t")
	if strings.ContainsAny(token, " \t") {
		return ""
	}
	return token
}

func (m *Middleware) UnmarshalCaddyfile(d *caddyfile.Dispenser) error {
	for d.Next() {
		if d.NextArg() {
			return d.Errf("dify_appdeploy_service_api_router takes no inline args; use the block form")
		}
		for d.NextBlock(0) {
			key := d.Val()
			switch key {
			case "enterprise_url":
				if !d.AllArgs(&m.EnterpriseURL) {
					return d.ArgErr()
				}
			case "inner_secret":
				if !d.AllArgs(&m.InnerSecret) {
					return d.ArgErr()
				}
			case "redis_dsn":
				if !d.AllArgs(&m.RedisDSN) {
					return d.ArgErr()
				}
			case "file_api_url":
				if !d.AllArgs(&m.FileAPIURL) {
					return d.ArgErr()
				}
			default:
				return d.Errf("unknown subdirective: %s", key)
			}
		}
	}
	return nil
}

func parseCaddyfile(h httpcaddyfile.Helper) (caddyhttp.MiddlewareHandler, error) {
	m := new(Middleware)
	err := m.UnmarshalCaddyfile(h.Dispenser)
	return m, err
}

var (
	_ caddy.Provisioner           = (*Middleware)(nil)
	_ caddy.CleanerUpper          = (*Middleware)(nil)
	_ caddyhttp.MiddlewareHandler = (*Middleware)(nil)
	_ caddyfile.Unmarshaler       = (*Middleware)(nil)
)
