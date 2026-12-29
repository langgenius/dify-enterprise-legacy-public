package credentialpatch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"github.com/langgenius/dify-enterprise/pkg/credentialregistry"
	"github.com/langgenius/dify-enterprise/pkg/gateway/logging"
	bufUtils "github.com/langgenius/dify-enterprise/pkg/util/buffer"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

func init() {
	caddy.RegisterModule(Middleware{})
	httpcaddyfile.RegisterHandlerDirective("dify_credential_patcher", parseCaddyfile)
}

type Middleware struct {
	Output     string `json:"output,omitempty"`
	cm         *credentialregistry.CredentialManager
	bufferPool *bufUtils.Pool
}

// ServeHTTP implements caddyhttp.MiddlewareHandler.
func (m Middleware) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	// Skip credential patching for OPTIONS requests (CORS preflight)
	if r.Method == http.MethodOptions {
		return next.ServeHTTP(w, r)
	}

	matches, patternType, ok := MatchPatterns(r)
	if !ok {
		// No pattern matched
		logging.Logger.Info("no pattern matched", "path", r.URL.Path)
		return next.ServeHTTP(w, r)
	}

	reqBody, err := io.ReadAll(r.Body)
	if err != nil {
		logging.Logger.Error("read request body failed", "error", err)
		return caddyhttp.Error(http.StatusBadRequest, err)
	}
	defer r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(reqBody))

	buf := m.bufferPool.Get()
	defer m.bufferPool.Put(buf)

	rec := caddyhttp.NewResponseRecorder(w, buf, func(status int, header http.Header) bool {
		return true
	})

	if err := next.ServeHTTP(rec, r); err != nil {
		return err
	}

	if rec.Status() >= 400 {
		// return the original response if status is error
		return rec.WriteResponse()
	}

	resBody := rec.Buffer().Bytes()
	var newBody []byte
	switch patternType {
	case credentialregistry.PatternTypeToolProvider:
		newBody, err = m.PatchToolResponse(resBody, matches)
	case credentialregistry.PatternTypeModelProvider:
		newBody, err = m.PatchModelResponse(resBody, matches)
	case credentialregistry.PatternTypeLoadBalancing:
		newBody, err = m.PatchLoadBalancingResponse(resBody, matches)
	default:
		return fmt.Errorf("unknown pattern type: %s", patternType)
	}
	if err != nil {
		logging.Logger.Error("patch response failed", "error", err)
		return caddyhttp.Error(http.StatusInternalServerError, err)
	}

	w.Header().Set("Content-Length", strconv.Itoa(len(newBody)))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(rec.Status())
	if _, err := io.Copy(w, bytes.NewReader(newBody)); err != nil {
		logging.Logger.Error("write patched body failed", "error", err)
		return err
	}

	return nil
}

func (m Middleware) PatchToolResponse(resBody []byte, matches Matched) ([]byte, error) {
	var res ListToolCredentialResponse
	if err := json.Unmarshal(resBody, &res); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response body: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), credentialregistry.LOCK_TIMEOUT)
	defer cancel()

	credIDs := make([]string, 0, len(res.Credentials))
	for _, cred := range res.Credentials {
		credIDs = append(credIDs, cred.ID)
	}

	exists, err := m.cm.BatchIsCredentialExists(ctx, credIDs)
	if err != nil {
		return nil, fmt.Errorf("failed to check if credentials exist: %v", err)
	}

	patchedCredentials := make([]ToolCredentialEntryPatched, 0, len(res.Credentials))
	cp, err := m.cm.GetCredentialPolicy(ctx, credentialregistry.PatternTypeToolProvider)
	if err != nil {
		return nil, fmt.Errorf("failed to get credential policy: %v", err)
	}

	for _, cred := range res.Credentials {
		credPatched := ToolCredentialEntryPatched{
			ToolCredentialEntry: cred,
		}

		credPatched.FromEnterprise = exists[cred.ID]
		if credPatched.FromEnterprise {
			// Global tokens are always allowed
			credPatched.NotAllowedToUse = false
		} else {
			// Local tokens are only allowed if plugin is permitted to use custom tokens
			credPatched.NotAllowedToUse = !cp.IsPluginAllowedToUseCustomToken(cred.Provider)
		}

		patchedCredentials = append(patchedCredentials, credPatched)
	}
	patched := ListToolCredentialResponsePatched{
		SupportedCredentialTypes:   res.SupportedCredentialTypes,
		IsOAuthCustomClientEnabled: res.IsOAuthCustomClientEnabled,
		Credentials:                patchedCredentials,
		AllowCustomToken:           cp.IsPluginAllowedToUseCustomToken(matches.Vars["provider"]),
	}

	ret, err := json.Marshal(patched)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal patched response: %v", err)
	}

	return ret, nil
}

func (m Middleware) PatchLoadBalancingResponse(resBody []byte, matches Matched) ([]byte, error) {
	var res ListProviderLoadBalancingCredentialResponse
	if err := json.Unmarshal(resBody, &res); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response body: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), credentialregistry.LOCK_TIMEOUT)
	defer cancel()

	cp, err := m.cm.GetCredentialPolicy(ctx, credentialregistry.PatternTypeModelProvider)
	if err != nil {
		return nil, fmt.Errorf("failed to get credential policy: %v", err)
	}

	credIDs := make([]string, 0, len(res.AvailableCredentials))
	for _, cred := range res.AvailableCredentials {
		credIDs = append(credIDs, cred.CredentialID)
	}
	exists, err := m.cm.BatchIsCredentialExists(ctx, credIDs)
	if err != nil {
		return nil, fmt.Errorf("failed to check if credentials exist: %v", err)
	}

	patched := ListProviderLoadBalancingCredentialResponsePatched{
		ListProviderLoadBalancingCredentialResponse: res,
		AvailableCredentials:                        make([]AvailableCredentialPatched, 0),
	}
	for _, cred := range res.AvailableCredentials {
		credPatched := AvailableCredentialPatched{
			AvailableCredential: cred,
		}
		credPatched.FromEnterprise = exists[cred.CredentialID]
		if credPatched.FromEnterprise {
			credPatched.NotAllowedToUse = false
		} else {
			credPatched.NotAllowedToUse = !cp.IsPluginAllowedToUseCustomToken(matches.Vars["provider"])
		}
		patched.AvailableCredentials = append(patched.AvailableCredentials, credPatched)
	}
	patched.AllowCustomToken = cp.IsPluginAllowedToUseCustomToken(matches.Vars["provider"])

	ret, err := json.Marshal(patched)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal patched response: %v", err)
	}

	return ret, nil
}

// validateCustomModel validates that a custom model has the required fields
func (m Middleware) validateCustomModel(customModel *CustomModel) error {
	if customModel.Model == "" {
		return fmt.Errorf("custom model must have a non-empty model name")
	}
	if customModel.ModelType == "" {
		return fmt.Errorf("custom model must have a non-empty model type")
	}
	return nil
}

// collectAllCredentialIDs collects all credential IDs from both general credentials and custom models
func (m Middleware) collectAllCredentialIDs(entry *ProviderEntry) []string {
	allCredIDs := make([]string, 0)

	// Collect from general credentials
	for _, cred := range entry.CustomConfiguration.AvailableCredentials {
		allCredIDs = append(allCredIDs, cred.CredentialID)
	}

	// Collect from custom models
	for _, customModel := range entry.CustomConfiguration.CustomModels {
		for _, cred := range customModel.AvailableModelCredentials {
			allCredIDs = append(allCredIDs, cred.CredentialID)
		}
	}

	return allCredIDs
}

func (m Middleware) patchCredentials(credentials []AvailableCredential, exists map[string]bool, provider string, cp *credentialregistry.CredentialPolicy) []AvailableCredentialPatched {
	patched := make([]AvailableCredentialPatched, 0, len(credentials))
	for _, cred := range credentials {
		credPatched := AvailableCredentialPatched{
			AvailableCredential: cred,
		}
		credPatched.FromEnterprise = exists[cred.CredentialID]
		if credPatched.FromEnterprise {
			credPatched.NotAllowedToUse = false
		} else {
			credPatched.NotAllowedToUse = !cp.IsPluginAllowedToUseCustomToken(provider)
		}
		patched = append(patched, credPatched)
	}
	return patched
}

func (m Middleware) PatchModelResponse(resBody []byte, matches Matched) ([]byte, error) {
	var res ListModelCredentialResponse
	if err := json.Unmarshal(resBody, &res); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response body: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), credentialregistry.LOCK_TIMEOUT)
	defer cancel()
	cp, err := m.cm.GetCredentialPolicy(ctx, credentialregistry.PatternTypeModelProvider)
	if err != nil {
		return nil, fmt.Errorf("failed to get credential policy: %v", err)
	}

	patched := ListModelCredentialResponsePatched{
		Data: make([]ProviderEntryPatched, 0, len(res.Data)),
	}
	for _, entry := range res.Data {
		allCredIDs := m.collectAllCredentialIDs(&entry)

		allExists, err := m.cm.BatchIsCredentialExists(ctx, allCredIDs)
		if err != nil {
			return nil, fmt.Errorf("failed to check if credentials exist: %v", err)
		}

		// Patch general model credentials
		patchedCredentials := m.patchCredentials(entry.CustomConfiguration.AvailableCredentials, allExists, entry.Provider, cp)

		// Patch custom models
		patchedCustomModels := make([]CustomModelPatched, 0, len(entry.CustomConfiguration.CustomModels))
		for _, customModel := range entry.CustomConfiguration.CustomModels {
			// Validate custom model before processing
			if err := m.validateCustomModel(&customModel); err != nil {
				return nil, fmt.Errorf("invalid custom model: %v", err)
			}

			patchedCustomModelCreds := m.patchCredentials(customModel.AvailableModelCredentials, allExists, entry.Provider, cp)
			patchedCustomModels = append(patchedCustomModels, CustomModelPatched{
				CustomModel:               customModel,
				AvailableModelCredentials: patchedCustomModelCreds,
			})
		}

		providerPatched := entry.GetPatchedProviderEntry(CustomConfigurationPatched{
			CustomConfiguration:  entry.CustomConfiguration,
			AvailableCredentials: patchedCredentials,
			CustomModels:         patchedCustomModels,
		})
		providerPatched.AllowCustomToken = cp.IsPluginAllowedToUseCustomToken(entry.Provider)
		patched.Data = append(patched.Data, providerPatched)
	}

	ret, err := json.Marshal(patched)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal patched response: %v", err)
	}

	return ret, nil
}

func (m Middleware) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.dify_credential_patcher",
		New: func() caddy.Module { return new(Middleware) },
	}
}

func (m *Middleware) Provision(ctx caddy.Context) error {
	if m.Output == "" {
		return fmt.Errorf("output is required")
	}

	rdb, err := redisutil.NewClientFromDSNAuto(m.Output, false)
	if err != nil {
		return err
	}
	m.cm = credentialregistry.NewCredentialManager(redisutil.NewDifyRedis(rdb))
	m.bufferPool = bufUtils.NewPool(bufUtils.KB*64, bufUtils.MB)
	return nil
}

func (m *Middleware) UnmarshalCaddyfile(d *caddyfile.Dispenser) error {
	for d.Next() {
		args := d.RemainingArgs()
		if len(args) != 1 {
			return d.ArgErr()
		}
		m.Output = args[0]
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
	_ caddyhttp.MiddlewareHandler = (*Middleware)(nil)
	_ caddyfile.Unmarshaler       = (*Middleware)(nil)
)
