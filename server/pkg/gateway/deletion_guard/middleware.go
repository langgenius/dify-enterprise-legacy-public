package deletion_guard

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"github.com/langgenius/dify-enterprise/pkg/difyapi"
)

const (
	directiveName              = "dify_deletion_guard"
	enterpriseSecretKeyHeader  = "Enterprise-Api-Secret-Key"
	enterpriseRequestTimeout   = 2 * time.Second
	appDeletablePath           = "/inner/api/app-deploy/lifecycle/app-deletable"
	sourceVersionDeletablePath = "/inner/api/app-deploy/lifecycle/source-version-deletable"

	appInUseCode      = "app_in_use"
	workflowInUseCode = "workflow_in_use"
	unavailableCode   = "app_deploy_unavailable"

	appInUseMessage      = "The app is deployed, or being deployed, to one or more environments. Undeploy it from every environment before deleting the app."
	workflowInUseMessage = "This workflow version is deployed, or being deployed, to one or more environments. Undeploy it from every environment before deleting the version."
	unavailableMessage   = "Cannot verify the deployment status of this resource right now. Please try again later."
)

func init() {
	caddy.RegisterModule(Middleware{})
	httpcaddyfile.RegisterHandlerDirective(directiveName, parseCaddyfile)
}

// Middleware rejects Dify console deletes whose target is still referenced by
// an AppDeploy deployment. Enterprise owns the verdict; the gateway only
// translates it into the Dify console error envelope.
type Middleware struct {
	EnterpriseURL string `json:"enterpriseUrl,omitempty"`
	InnerSecret   string `json:"innerSecret,omitempty"`

	httpClient        *http.Client
	enterpriseBaseURL *url.URL
}

// CaddyModule returns the Caddy module information.
func (Middleware) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.dify_deletion_guard",
		New: func() caddy.Module { return new(Middleware) },
	}
}

// Provision validates the Enterprise connection used for the deletion check.
func (m *Middleware) Provision(caddy.Context) error {
	replacer := caddy.NewReplacer()
	m.EnterpriseURL = replacer.ReplaceAll(m.EnterpriseURL, "")
	m.InnerSecret = replacer.ReplaceAll(m.InnerSecret, "")

	if strings.TrimSpace(m.EnterpriseURL) == "" {
		return fmt.Errorf("%s: enterprise_url is required", directiveName)
	}
	if strings.TrimSpace(m.InnerSecret) == "" {
		return fmt.Errorf("%s: inner_secret is required", directiveName)
	}

	endpoint, err := url.Parse(m.EnterpriseURL)
	if err != nil {
		return fmt.Errorf("%s: parse enterprise_url: %w", directiveName, err)
	}
	if endpoint.Scheme != "http" && endpoint.Scheme != "https" {
		return fmt.Errorf("%s: enterprise_url must use http or https", directiveName)
	}
	if endpoint.Host == "" {
		return fmt.Errorf("%s: enterprise_url host is required", directiveName)
	}
	if endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return fmt.Errorf("%s: enterprise_url must not include query or fragment", directiveName)
	}

	m.enterpriseBaseURL = endpoint
	m.httpClient = &http.Client{Timeout: enterpriseRequestTimeout}
	return nil
}

// ServeHTTP blocks a guarded delete unless Enterprise confirms the target is
// deletable. An unreachable Enterprise fails closed: deleting a source version
// that a deployment still serves is not recoverable by retrying.
func (m *Middleware) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	target, ok := matchDelete(r)
	if !ok {
		return next.ServeHTTP(w, r)
	}

	deletable, err := m.checkDeletable(r.Context(), target)
	if err != nil {
		return writeError(w, http.StatusServiceUnavailable, unavailableCode, unavailableMessage)
	}
	if !deletable {
		return writeError(w, http.StatusConflict, target.code(), target.message())
	}
	return next.ServeHTTP(w, r)
}

// target is the Dify resource a guarded DELETE would remove. An empty
// sourceVersionID means the whole app.
type target struct {
	appID           string
	sourceVersionID string
}

func (t target) code() string {
	if t.sourceVersionID == "" {
		return appInUseCode
	}
	return workflowInUseCode
}

func (t target) message() string {
	if t.sourceVersionID == "" {
		return appInUseMessage
	}
	return workflowInUseMessage
}

func matchDelete(r *http.Request) (target, bool) {
	if r.Method != http.MethodDelete {
		return target{}, false
	}
	parts := strings.Split(r.URL.Path, "/")
	if len(parts) < 5 || parts[0] != "" || parts[1] != "console" || parts[2] != "api" || parts[3] != "apps" || parts[4] == "" {
		return target{}, false
	}
	switch {
	case len(parts) == 5:
		return target{appID: parts[4]}, true
	case len(parts) == 7 && parts[5] == "workflows" && parts[6] != "":
		return target{appID: parts[4], sourceVersionID: parts[6]}, true
	default:
		return target{}, false
	}
}

func (m *Middleware) checkDeletable(ctx context.Context, target target) (bool, error) {
	path := appDeletablePath
	payload := checkRequest{AppID: target.appID}
	if target.sourceVersionID != "" {
		path = sourceVersionDeletablePath
		payload.SourceVersionID = target.sourceVersionID
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return false, fmt.Errorf("%s: encode Enterprise request: %w", directiveName, err)
	}

	requestCtx, cancel := context.WithTimeout(ctx, enterpriseRequestTimeout)
	defer cancel()
	endpoint := strings.TrimRight(m.enterpriseBaseURL.String(), "/") + path
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return false, fmt.Errorf("%s: create Enterprise request: %w", directiveName, err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(enterpriseSecretKeyHeader, m.InnerSecret)

	response, err := m.httpClient.Do(request)
	if err != nil {
		return false, fmt.Errorf("%s: query Enterprise: %w", directiveName, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, response.Body)
		return false, fmt.Errorf("%s: Enterprise returned status %d", directiveName, response.StatusCode)
	}

	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		return false, fmt.Errorf("%s: read Enterprise response: %w", directiveName, err)
	}
	var decoded checkResponse
	if err := json.Unmarshal(responseBody, &decoded); err != nil {
		return false, fmt.Errorf("%s: decode Enterprise response: %w", directiveName, err)
	}
	return decoded.Deletable, nil
}

// writeError emits the Dify error envelope so the web client toasts the message
// and can localize by code. no-store keeps a guarded DELETE verdict out of any
// cache between here and the console.
func writeError(w http.ResponseWriter, status int, code, message string) error {
	w.Header().Set("Cache-Control", "no-store")
	return difyapi.WriteError(w, status, code, message)
}

// UnmarshalCaddyfile parses the deletion guard directive.
func (m *Middleware) UnmarshalCaddyfile(d *caddyfile.Dispenser) error {
	for d.Next() {
		if d.NextArg() {
			return d.Errf("%s takes no inline args; use the block form", directiveName)
		}
		for d.NextBlock(0) {
			switch d.Val() {
			case "enterprise_url":
				if !d.AllArgs(&m.EnterpriseURL) {
					return d.ArgErr()
				}
			case "inner_secret":
				if !d.AllArgs(&m.InnerSecret) {
					return d.ArgErr()
				}
			default:
				return d.Errf("unknown subdirective: %s", d.Val())
			}
		}
	}
	return nil
}

func parseCaddyfile(h httpcaddyfile.Helper) (caddyhttp.MiddlewareHandler, error) {
	middleware := new(Middleware)
	return middleware, middleware.UnmarshalCaddyfile(h.Dispenser)
}

type checkRequest struct {
	AppID           string `json:"appId"`
	SourceVersionID string `json:"sourceVersionId,omitempty"`
}

type checkResponse struct {
	Deletable bool `json:"deletable"`
}

var (
	_ caddy.Provisioner           = (*Middleware)(nil)
	_ caddyhttp.MiddlewareHandler = (*Middleware)(nil)
	_ caddyfile.Unmarshaler       = (*Middleware)(nil)
)
