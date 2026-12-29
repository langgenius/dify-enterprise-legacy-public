package workflow_deployment_patch

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

const (
	directiveName              = "dify_workflow_deployment_patcher"
	enterpriseSecretKeyHeader  = "Enterprise-Api-Secret-Key"
	enterpriseRequestTimeout   = 500 * time.Millisecond
	batchDeploymentsPathPrefix = "/inner/api/app-deploy/apps/"
	batchDeploymentsPathSuffix = "/workflows/source-version-deployments:batchGet"
)

func init() {
	caddy.RegisterModule(Middleware{})
	httpcaddyfile.RegisterHandlerDirective(directiveName, parseCaddyfile)
}

// Middleware adds the AppDeploy environments for each workflow source version
// returned by Dify's workflow list endpoint.
type Middleware struct {
	EnterpriseURL string `json:"enterpriseUrl,omitempty"`
	InnerSecret   string `json:"innerSecret,omitempty"`

	httpClient        *http.Client
	enterpriseBaseURL *url.URL
}

// CaddyModule returns the Caddy module information.
func (Middleware) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.dify_workflow_deployment_patcher",
		New: func() caddy.Module { return new(Middleware) },
	}
}

// Provision validates the Enterprise connection used for enrichment.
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

// ServeHTTP enriches successful Dify workflow list responses. Non-successful
// Dify responses are relayed unchanged and never query Enterprise.
func (m *Middleware) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	appID, ok := matchWorkflowList(r)
	if !ok {
		return next.ServeHTTP(w, r)
	}
	r.Header.Del("If-Modified-Since")
	r.Header.Del("If-None-Match")

	var body bytes.Buffer
	recorder := caddyhttp.NewResponseRecorder(w, &body, func(int, http.Header) bool {
		return true
	})
	if err := next.ServeHTTP(recorder, r); err != nil {
		return err
	}
	if recorder.Status() != http.StatusOK {
		return recorder.WriteResponse()
	}

	responseBody, err := decodeResponseBody(body.Bytes(), recorder.Header().Get("Content-Encoding"))
	if err != nil {
		clearPatchedResponseHeaders(w.Header())
		return caddyhttp.Error(http.StatusBadGateway, fmt.Errorf("%s: decode Dify workflow response: %w", directiveName, err))
	}
	patchedBody, err := m.patchResponse(r.Context(), appID, responseBody)
	if err != nil {
		clearPatchedResponseHeaders(w.Header())
		return caddyhttp.Error(http.StatusBadGateway, err)
	}

	clearPatchedResponseHeaders(w.Header())
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(patchedBody)))
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(recorder.Status())
	_, err = w.Write(patchedBody)
	return err
}

func matchWorkflowList(r *http.Request) (string, bool) {
	if r.Method != http.MethodGet {
		return "", false
	}
	parts := strings.Split(r.URL.Path, "/")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "console" || parts[2] != "api" || parts[3] != "apps" || parts[4] == "" || parts[5] != "workflows" {
		return "", false
	}
	return parts[4], true
}

func decodeResponseBody(body []byte, contentEncoding string) ([]byte, error) {
	switch strings.TrimSpace(strings.ToLower(contentEncoding)) {
	case "", "identity":
		return body, nil
	case "gzip":
		reader, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		decompressed, readErr := io.ReadAll(reader)
		closeErr := reader.Close()
		if readErr != nil {
			return nil, readErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		return decompressed, nil
	default:
		return nil, fmt.Errorf("unsupported content encoding %q", contentEncoding)
	}
}

func clearPatchedResponseHeaders(header http.Header) {
	header.Del("Accept-Ranges")
	header.Del("Content-Encoding")
	header.Del("Content-MD5")
	header.Del("Content-Range")
	header.Del("Digest")
	header.Del("ETag")
	header.Del("Expires")
	header.Del("Last-Modified")
	header.Del("Content-Length")
}

func (m *Middleware) patchResponse(ctx context.Context, appID string, body []byte) ([]byte, error) {
	var response map[string]json.RawMessage
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("%s: decode Dify workflow response: %w", directiveName, err)
	}

	rawItems, ok := response["items"]
	if !ok {
		return nil, fmt.Errorf("%s: Dify workflow response has no items", directiveName)
	}
	var items []json.RawMessage
	if err := json.Unmarshal(rawItems, &items); err != nil {
		return nil, fmt.Errorf("%s: Dify workflow response items: %w", directiveName, err)
	}

	sourceVersionIDs := make([]string, 0, len(items))
	for _, rawItem := range items {
		id, err := workflowID(rawItem)
		if err != nil {
			return nil, fmt.Errorf("%s: Dify workflow response item: %w", directiveName, err)
		}
		sourceVersionIDs = append(sourceVersionIDs, id)
	}
	if len(sourceVersionIDs) == 0 {
		return body, nil
	}

	environmentsBySourceVersion, err := m.queryEnvironments(ctx, appID, sourceVersionIDs)
	if err != nil {
		return nil, err
	}
	for index, rawItem := range items {
		item, err := addEnvironments(rawItem, environmentsBySourceVersion[sourceVersionIDs[index]])
		if err != nil {
			return nil, fmt.Errorf("%s: patch Dify workflow response item: %w", directiveName, err)
		}
		items[index] = item
	}

	patchedItems, err := json.Marshal(items)
	if err != nil {
		return nil, fmt.Errorf("%s: encode Dify workflow response items: %w", directiveName, err)
	}
	response["items"] = patchedItems
	patchedResponse, err := json.Marshal(response)
	if err != nil {
		return nil, fmt.Errorf("%s: encode Dify workflow response: %w", directiveName, err)
	}
	return patchedResponse, nil
}

func workflowID(rawItem json.RawMessage) (string, error) {
	var item map[string]json.RawMessage
	if err := json.Unmarshal(rawItem, &item); err != nil {
		return "", err
	}
	rawID, ok := item["id"]
	if !ok {
		return "", fmt.Errorf("id is required")
	}
	var id string
	if err := json.Unmarshal(rawID, &id); err != nil {
		return "", fmt.Errorf("decode id: %w", err)
	}
	if id == "" {
		return "", fmt.Errorf("id is required")
	}
	return id, nil
}

func addEnvironments(rawItem json.RawMessage, environments []environment) (json.RawMessage, error) {
	var item map[string]json.RawMessage
	if err := json.Unmarshal(rawItem, &item); err != nil {
		return nil, err
	}
	rawEnvironments, err := json.Marshal(environments)
	if err != nil {
		return nil, err
	}
	item["environments"] = rawEnvironments
	return json.Marshal(item)
}

func (m *Middleware) queryEnvironments(ctx context.Context, appID string, sourceVersionIDs []string) (map[string][]environment, error) {
	body, err := json.Marshal(batchGetRequest{SourceVersionIDs: sourceVersionIDs})
	if err != nil {
		return nil, fmt.Errorf("%s: encode Enterprise request: %w", directiveName, err)
	}
	requestCtx, cancel := context.WithTimeout(ctx, enterpriseRequestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, m.batchGetURL(appID), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%s: create Enterprise request: %w", directiveName, err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(enterpriseSecretKeyHeader, m.InnerSecret)

	response, err := m.httpClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("%s: query Enterprise: %w", directiveName, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, response.Body)
		return nil, fmt.Errorf("%s: Enterprise returned status %d", directiveName, response.StatusCode)
	}

	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("%s: read Enterprise response: %w", directiveName, err)
	}
	var batchResponse batchGetResponse
	if err := json.Unmarshal(responseBody, &batchResponse); err != nil {
		return nil, fmt.Errorf("%s: decode Enterprise response: %w", directiveName, err)
	}
	return validateBatchResponse(sourceVersionIDs, batchResponse.Items)
}

func (m *Middleware) batchGetURL(appID string) string {
	return strings.TrimRight(m.enterpriseBaseURL.String(), "/") + batchDeploymentsPathPrefix + url.PathEscape(appID) + batchDeploymentsPathSuffix
}

func validateBatchResponse(sourceVersionIDs []string, items []batchGetItem) (map[string][]environment, error) {
	if len(items) != len(sourceVersionIDs) {
		return nil, fmt.Errorf("%s: Enterprise returned %d items for %d source versions", directiveName, len(items), len(sourceVersionIDs))
	}
	expected := make(map[string]struct{}, len(sourceVersionIDs))
	for _, id := range sourceVersionIDs {
		if _, exists := expected[id]; exists {
			return nil, fmt.Errorf("%s: Dify workflow response contains duplicate id %q", directiveName, id)
		}
		expected[id] = struct{}{}
	}

	environmentsBySourceVersion := make(map[string][]environment, len(items))
	for _, item := range items {
		if _, ok := expected[item.SourceVersionID]; !ok {
			return nil, fmt.Errorf("%s: Enterprise returned unexpected source version %q", directiveName, item.SourceVersionID)
		}
		if _, exists := environmentsBySourceVersion[item.SourceVersionID]; exists {
			return nil, fmt.Errorf("%s: Enterprise returned duplicate source version %q", directiveName, item.SourceVersionID)
		}
		environments := item.Environments
		if environments == nil {
			environments = []environment{}
		}
		for _, environment := range environments {
			if environment.ID == "" || environment.Name == "" {
				return nil, fmt.Errorf("%s: Enterprise returned invalid environment", directiveName)
			}
		}
		environmentsBySourceVersion[item.SourceVersionID] = environments
	}
	return environmentsBySourceVersion, nil
}

// UnmarshalCaddyfile parses the workflow deployment patcher directive.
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

type batchGetRequest struct {
	SourceVersionIDs []string `json:"sourceVersionIds"`
}

type batchGetResponse struct {
	Items []batchGetItem `json:"items"`
}

type batchGetItem struct {
	SourceVersionID string        `json:"sourceVersionId"`
	Environments    []environment `json:"environments"`
}

type environment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var (
	_ caddy.Provisioner           = (*Middleware)(nil)
	_ caddyhttp.MiddlewareHandler = (*Middleware)(nil)
	_ caddyfile.Unmarshaler       = (*Middleware)(nil)
)
