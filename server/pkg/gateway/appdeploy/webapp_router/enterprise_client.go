package webapp_router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"google.golang.org/protobuf/encoding/protojson"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
)

const enterpriseSecretKeyHeader = "Enterprise-Api-Secret-Key"

func (m *Middleware) lookup(
	r *http.Request,
	appCode string,
	passport string,
) (*v1.ResolveWebAppRouteResponse, error) {
	body, err := json.Marshal(struct {
		AppCode  string `json:"app_code"`
		Passport string `json:"passport"`
	}{
		AppCode:  appCode,
		Passport: passport,
	})
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(r.Context(), enterpriseTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.lookupURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(enterpriseSecretKeyHeader, m.InnerSecret)

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil, fmt.Errorf("enterprise returned status %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var reply v1.ResolveWebAppRouteResponse
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, &reply); err != nil {
		return nil, fmt.Errorf("decode reply: %w", err)
	}
	return &reply, nil
}
