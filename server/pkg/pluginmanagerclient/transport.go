package pluginmanagerclient

import (
	"net/http"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
)

type authTransport struct {
	apiKey string
	base   http.RoundTripper
}

func (t *authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set(v1.InnerAPISecretHeader, t.apiKey)
	if key, ok := req.Context().Value(credentialIdempotencyKey{}).(string); ok {
		req.Header.Set("Idempotency-Key", key)
	}
	obstrace.SetTraceparentHeader(req.Context(), req.Header)
	return t.base.RoundTrip(req)
}
