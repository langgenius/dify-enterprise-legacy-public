package webapp_router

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

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/gateway/appdeploy/runtimeproxy"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

const environmentWebAppPrefix = "/api/environment/"

const headerAppPassport = "X-App-Passport"

var contextHeaders = []string{
	apprunnerroute.HeaderClientUpstream,
	runtimeidentity.Header,
}

const enterpriseTimeout = 500 * time.Millisecond

const codeFileGrantUnavailable = "file_grant_unavailable"

const (
	pathFilesUpload       = "files/upload"
	pathFilesRemoteUpload = "files/remote-upload"
	pathWorkflowsRun      = "workflows/run"
	pathChatMessages      = "chat-messages"
)

func init() {
	caddy.RegisterModule(Middleware{})
	httpcaddyfile.RegisterHandlerDirective("dify_appdeploy_webapp_router", parseCaddyfile)
}

type Middleware struct {
	EnterpriseURL string `json:"enterpriseUrl,omitempty"`
	InnerSecret   string `json:"innerSecret,omitempty"`
	RedisDSN      string `json:"redisDsn,omitempty"`
	DifyURL       string `json:"difyUrl,omitempty"`

	httpClient         *http.Client
	lookupURL          string
	enterpriseUpstream string
	difyUpstream       string
	proxy              *runtimeproxy.Proxy
	redisCli           redis.UniversalClient
}

func (Middleware) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.dify_appdeploy_webapp_router",
		New: func() caddy.Module { return new(Middleware) },
	}
}

func (m *Middleware) Provision(ctx caddy.Context) error {
	repl := caddy.NewReplacer()
	m.EnterpriseURL = repl.ReplaceAll(m.EnterpriseURL, "")
	m.InnerSecret = repl.ReplaceAll(m.InnerSecret, "")
	m.RedisDSN = repl.ReplaceAll(m.RedisDSN, "")
	m.DifyURL = repl.ReplaceAll(m.DifyURL, "")

	if m.EnterpriseURL == "" {
		return fmt.Errorf("dify_appdeploy_webapp_router: enterprise_url is required")
	}
	if strings.TrimSpace(m.InnerSecret) == "" {
		return fmt.Errorf("dify_appdeploy_webapp_router: inner_secret is required")
	}
	if strings.TrimSpace(m.RedisDSN) == "" {
		return fmt.Errorf("dify_appdeploy_webapp_router: redis_dsn is required")
	}
	if strings.TrimSpace(m.DifyURL) == "" {
		return fmt.Errorf("dify_appdeploy_webapp_router: dify_url is required")
	}

	endpoint, err := url.Parse(m.EnterpriseURL)
	if err != nil {
		return fmt.Errorf("dify_appdeploy_webapp_router: parse enterprise_url: %w", err)
	}
	if endpoint.Scheme != "http" && endpoint.Scheme != "https" {
		return fmt.Errorf("dify_appdeploy_webapp_router: enterprise_url must use http or https")
	}
	if endpoint.Host == "" {
		return fmt.Errorf("dify_appdeploy_webapp_router: enterprise_url host is required")
	}
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + "/inner/api/app-deploy/web-app-route"
	m.lookupURL = endpoint.String()
	m.enterpriseUpstream = endpoint.Host

	difyEndpoint, err := url.Parse(m.DifyURL)
	if err != nil {
		return fmt.Errorf("dify_appdeploy_webapp_router: parse dify_url: %w", err)
	}
	if difyEndpoint.Scheme != "http" && difyEndpoint.Scheme != "https" {
		return fmt.Errorf("dify_appdeploy_webapp_router: dify_url must use http or https")
	}
	if difyEndpoint.Host == "" {
		return fmt.Errorf("dify_appdeploy_webapp_router: dify_url host is required")
	}
	m.difyUpstream = difyEndpoint.Host

	m.httpClient = &http.Client{Timeout: enterpriseTimeout}
	redisEndpoint, err := url.Parse(m.RedisDSN)
	if err != nil {
		return fmt.Errorf("dify_appdeploy_webapp_router: parse redis_dsn: %w", err)
	}
	if !strings.HasPrefix(redisEndpoint.Scheme, "redis") {
		return fmt.Errorf("dify_appdeploy_webapp_router: parse redis_dsn: unsupported scheme %q",
			redisEndpoint.Scheme)
	}
	// go-redis fills a missing host in with localhost:6379, so a typo in the DSN
	// silently dials the gateway's own pod instead of failing to start.
	if redisEndpoint.Host == "" {
		return fmt.Errorf("dify_appdeploy_webapp_router: redis_dsn host is required")
	}
	redisCli, err := redisutil.NewClientFromDSNAuto(m.RedisDSN, false)
	if err != nil {
		return fmt.Errorf("dify_appdeploy_webapp_router: connect to redis: %w", err)
	}
	m.proxy, err = runtimeproxy.New(m.InnerSecret, redisCli)
	if err != nil {
		_ = redisCli.Close()
		return fmt.Errorf("dify_appdeploy_webapp_router: create runtime proxy: %w", err)
	}
	m.redisCli = redisCli
	return nil
}

// Cleanup runs even when Provision returned an error, so it cannot assume
// Provision got as far as dialling Redis. Dereferencing the client anyway turns
// every configuration mistake into a nil-pointer panic that buries the message
// explaining what was actually wrong.
func (m *Middleware) Cleanup() error {
	if m.redisCli == nil {
		return nil
	}
	return m.redisCli.Close()
}

func (m *Middleware) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	for _, header := range contextHeaders {
		r.Header.Del(header)
	}

	code, path, environmentRequest := parseEnvironmentWebAppRequest(r.URL.Path)
	if !environmentRequest {
		return unsupportedEndpoint(w)
	}
	isFileRequest := path == pathFilesUpload || path == pathFilesRemoteUpload
	switch {
	case apprunnerroute.IsEnvironmentWebAppEnterpriseEndpoint(path):
		caddyhttp.SetVar(r.Context(), runtimeproxy.UpstreamVar, m.enterpriseUpstream)
		return next.ServeHTTP(w, r)
	case isEnvironmentWebAppRunPath(path), isEnvironmentWebAppStopPath(path):
		r.URL.Path = "/v1/" + path
		r.URL.RawPath = ""
	case isFileRequest:
		// The dify-shaped path is set once the lookup carries a grant.
	default:
		return unsupportedEndpoint(w)
	}
	passport := r.Header.Get(headerAppPassport)
	if code == "" || passport == "" {
		return runtimeproxy.WriteError(w, runtimeproxy.Response{
			Status:  http.StatusUnauthorized,
			Code:    runtimeproxy.CodeUnauthorized,
			Message: "invalid webapp credentials",
		})
	}
	credentialDigest := apprunnerroute.RouteDigest(m.InnerSecret, code+"\x00"+passport)
	r.Header.Del(headerAppPassport)
	r.Header.Del("Authorization")
	r.Header.Del("Cookie")
	r.Header.Del("X-CSRF-Token")
	if taskID, ok := runtimeproxy.StopTaskID(r.URL.Path); ok {
		return m.serveTaskStop(w, r, next, taskID, code, passport, credentialDigest)
	}

	reply, err := m.lookup(r, code, passport)
	if err != nil {
		return runtimeproxy.WriteError(w, runtimeproxy.EnterpriseUnavailable())
	}

	resolution := apprunnerroute.WebAppResolutionFromResolveResponse(reply)
	if isFileRequest {
		return m.serveUpload(w, r, next, resolution, path)
	}
	if denial, denied := runtimeproxy.DenyWebApp(resolution.Decision); denied {
		return runtimeproxy.WriteError(w, denial)
	}
	return m.proxy.Forward(w, r, next, runtimeproxy.Request{
		Route:            resolution.Route,
		InvokeFrom:       runtimeidentity.InvokeFromWebApp,
		UserID:           resolution.UserID,
		UserFrom:         resolution.UserFrom,
		UserAuthType:     resolution.UserAuthType,
		CredentialDigest: credentialDigest,
		StartsTask:       isEnvironmentWebAppRunPath(strings.TrimPrefix(r.URL.Path, "/v1/")),
	})
}

func unsupportedEndpoint(w http.ResponseWriter) error {
	return runtimeproxy.WriteError(w, runtimeproxy.Response{
		Status:  http.StatusNotFound,
		Code:    runtimeproxy.CodeNotFound,
		Message: "unsupported environment webapp endpoint",
	})
}

func parseEnvironmentWebAppRequest(path string) (string, string, bool) {
	rest, ok := strings.CutPrefix(path, environmentWebAppPrefix)
	if !ok {
		return "", "", false
	}
	appCode, endpoint, ok := strings.Cut(rest, "/")
	if !ok || appCode == "" {
		return "", "", false
	}
	return appCode, endpoint, true
}

func isEnvironmentWebAppRunPath(path string) bool {
	return path == pathWorkflowsRun || path == pathChatMessages
}

// isEnvironmentWebAppStopPath must agree with runtimeproxy.StopTaskID about what
// a task id is.
func isEnvironmentWebAppStopPath(path string) bool {
	parts := strings.Split(path, "/")
	if len(parts) == 4 && parts[0] == "workflows" && parts[1] == "tasks" &&
		runtimeproxy.CanonicalTaskID(parts[2]) && parts[3] == "stop" {
		return true
	}
	return len(parts) == 3 && parts[0] == pathChatMessages &&
		runtimeproxy.CanonicalTaskID(parts[1]) && parts[2] == "stop"
}

// serveUpload never touches the app-runner route: the session grant already
// carries the caller's identity, so the request goes straight to dify with the
// body streamed through untouched. Readiness is irrelevant here (a rolling
// deployment still accepts uploads), so only the two auth decisions from the
// lookup are recognized; anything else -- including a soft grant-mint failure
// -- is reported as unavailable.
func (m *Middleware) serveUpload(
	w http.ResponseWriter,
	r *http.Request,
	next caddyhttp.Handler,
	resolution apprunnerroute.WebAppResolution,
	path string,
) error {
	if denial, denied := denyWebAppCaller(resolution.Decision); denied {
		return runtimeproxy.WriteError(w, denial)
	}
	if resolution.FileGrant == "" {
		return runtimeproxy.WriteError(w, runtimeproxy.Response{
			Status:  http.StatusServiceUnavailable,
			Code:    codeFileGrantUnavailable,
			Message: "file upload is temporarily unavailable",
		})
	}
	r.URL.Path = "/files/appdeploy/" + strings.TrimPrefix(path, "files/")
	r.URL.RawPath = ""
	r.Header.Set("Authorization", "Bearer "+resolution.FileGrant)
	caddyhttp.SetVar(r.Context(), runtimeproxy.UpstreamVar, m.difyUpstream)
	return next.ServeHTTP(w, r)
}

func (m *Middleware) serveTaskStop(
	w http.ResponseWriter,
	r *http.Request,
	next caddyhttp.Handler,
	taskID string,
	code string,
	passport string,
	credentialDigest string,
) error {
	session, denial := m.proxy.ResolveStop(
		r.Context(), taskID, runtimeidentity.InvokeFromWebApp, credentialDigest)
	if denial != nil {
		if denial.Unroutable() {
			return m.serveUnroutedTaskStop(w, r, code, passport)
		}
		return runtimeproxy.WriteError(w, *denial)
	}
	session.Apply(r)
	return next.ServeHTTP(w, r)
}

// serveUnroutedTaskStop answers a stop we cannot route. Dify reports an unknown
// task id as a success -- a stop that arrives after the turn ended is the normal
// case, not a credential failure -- so an authenticated caller gets the same
// answer here. The passport is still checked: only the run's serving state is
// irrelevant to a stop.
func (m *Middleware) serveUnroutedTaskStop(
	w http.ResponseWriter,
	r *http.Request,
	code string,
	passport string,
) error {
	reply, err := m.lookup(r, code, passport)
	if err != nil {
		return runtimeproxy.WriteError(w, runtimeproxy.EnterpriseUnavailable())
	}
	if denial, denied := denyWebAppCaller(apprunnerroute.WebAppDecision(reply.GetDecision())); denied {
		return runtimeproxy.WriteError(w, denial)
	}
	return runtimeproxy.WriteTaskStopped(w)
}

// denyWebAppCaller answers only the decisions about the caller. A request that
// never reaches app-runner -- an upload, a stop for a finished turn -- is
// indifferent to how the deployment is serving, so those decisions do not
// deny it.
func denyWebAppCaller(decision apprunnerroute.WebAppDecision) (runtimeproxy.Response, bool) {
	switch decision {
	case apprunnerroute.WebAppPassportInvalid, apprunnerroute.WebAppAccessDenied:
		return runtimeproxy.DenyWebApp(decision)
	default:
		return runtimeproxy.Response{}, false
	}
}

func (m *Middleware) UnmarshalCaddyfile(d *caddyfile.Dispenser) error {
	for d.Next() {
		if d.NextArg() {
			return d.Errf("dify_appdeploy_webapp_router takes no inline args; use the block form")
		}
		for d.NextBlock(0) {
			switch key := d.Val(); key {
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
			case "dify_url":
				if !d.AllArgs(&m.DifyURL) {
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
