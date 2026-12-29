package service_api_router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"google.golang.org/protobuf/encoding/protojson"

	appdeployv1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
)

// enterpriseSecretKeyHeader mirrors pkg/enterprise/middleware.EnterpriseSecretKeyHeader
// (and pkg/enterpriseclient's copy): declared locally so the Caddy gateway
// binary does not link the enterprise monolith (biz + ent) just to read one
// header name.
const enterpriseSecretKeyHeader = "Enterprise-Api-Secret-Key"

// lookup sends the plaintext token in a POST body so it does not land in URL logs.
func (m *Middleware) lookup(ctx context.Context, token string) (apprunnerroute.APITokenResolution, int, error) {
	body, err := json.Marshal(struct {
		Token string `json:"token"`
	}{Token: token})
	if err != nil {
		return apprunnerroute.APITokenResolution{}, 0, err
	}

	ctx, cancel := context.WithTimeout(ctx, enterpriseTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.lookupURL, bytes.NewReader(body))
	if err != nil {
		return apprunnerroute.APITokenResolution{}, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(enterpriseSecretKeyHeader, m.InnerSecret)

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return apprunnerroute.APITokenResolution{}, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, resp.Body)
		return apprunnerroute.APITokenResolution{}, resp.StatusCode, nil
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return apprunnerroute.APITokenResolution{}, 0, err
	}
	// The reply carries the target kind as a proto enum (protojson wire); map it
	// back onto the gateway's domain-string vocabulary via the shared translation.
	var reply appdeployv1.ResolveApiTokenRouteResponse
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, &reply); err != nil {
		return apprunnerroute.APITokenResolution{}, 0, fmt.Errorf("decode reply: %w", err)
	}
	return apprunnerroute.APITokenResolutionFromResolveResponse(&reply), http.StatusOK, nil
}
