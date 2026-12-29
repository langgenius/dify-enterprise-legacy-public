package probe

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/otel/common"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
)

func TestNewProbeConfigFromEndpointConfig_JSONEncoding(t *testing.T) {
	cfg, err := NewProbeConfigFromEndpointConfig(&sysconf.OtelExporterEndpoint{
		Endpoint: "http://otel:4318",
		Protocol: sysconf.ExporterProtocolHttpJson,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Protocol != ProtocolHTTP || !cfg.JSONEncoding {
		t.Errorf("http/json should map to HTTP protocol with JSONEncoding=true, got %+v", cfg)
	}

	cfg, err = NewProbeConfigFromEndpointConfig(&sysconf.OtelExporterEndpoint{
		Endpoint: "http://otel:4318",
		Protocol: sysconf.ExporterProtocolHttpProtobuf,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.JSONEncoding {
		t.Errorf("http/protobuf must not use JSON encoding")
	}
}

func TestProbe_HTTPJSONSendsJSONPayload(t *testing.T) {
	gotPaths := make(map[string]bool)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", ct)
		}
		if auth := r.Header.Get("Authorization"); auth != "Bearer token" {
			t.Errorf("Authorization = %q, want Bearer token", auth)
		}
		body, _ := io.ReadAll(r.Body)
		if !json.Valid(body) {
			t.Errorf("probe body is not valid JSON: %s", body)
		}
		gotPaths[r.URL.Path] = true
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	_, err := Probe(context.Background(), &ProbeConfig{
		EndpointURL:  srv.URL,
		Protocol:     ProtocolHTTP,
		JSONEncoding: true,
		Insecure:     true,
		Timeout:      5 * time.Second,
		Headers:      map[string]string{"Authorization": "Bearer token"},
		Signals:      []common.SignalType{common.SignalTypeTrace, common.SignalTypeMetric, common.SignalTypeLog},
	})
	if err != nil {
		t.Fatalf("Probe returned error: %v", err)
	}
	for _, p := range []string{"/v1/traces", "/v1/metrics", "/v1/logs"} {
		if !gotPaths[p] {
			t.Errorf("expected probe request to %s", p)
		}
	}
}

func TestProbe_HTTPJSONReportsNon2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		_, _ = w.Write([]byte("json not supported"))
	}))
	defer srv.Close()

	_, err := Probe(context.Background(), &ProbeConfig{
		EndpointURL:  srv.URL,
		Protocol:     ProtocolHTTP,
		JSONEncoding: true,
		Insecure:     true,
		Timeout:      5 * time.Second,
		Signals:      []common.SignalType{common.SignalTypeLog},
	})
	if err == nil {
		t.Fatalf("expected error for HTTP 415 response")
	}
}
