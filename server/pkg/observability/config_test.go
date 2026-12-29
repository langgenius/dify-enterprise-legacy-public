package observability

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	logglobal "go.opentelemetry.io/otel/log/global"
)

func TestConfig_Validate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		cfg     Config
		wantErr string
	}{
		{
			name: "valid grpc config passes",
			cfg: Config{
				Endpoint:           "enterprise-collector:4317",
				Protocol:           "grpc",
				TracesSamplerRatio: 0.1,
			},
			wantErr: "",
		},
		{
			name: "valid http config passes",
			cfg: Config{
				Endpoint:           "http://enterprise-collector:4318",
				Protocol:           "http/protobuf",
				TracesSamplerRatio: 1,
			},
			wantErr: "",
		},
		{
			name: "empty protocol defaults to grpc and passes",
			cfg: Config{
				Endpoint:           "enterprise-collector:4317",
				Protocol:           "",
				TracesSamplerRatio: 0,
			},
			wantErr: "",
		},
		{
			name: "empty endpoint fails",
			cfg: Config{
				Endpoint:           "",
				Protocol:           "grpc",
				TracesSamplerRatio: 0.1,
			},
			wantErr: "endpoint is required",
		},
		{
			name: "unsupported protocol fails",
			cfg: Config{
				Endpoint:           "enterprise-collector:4317",
				Protocol:           "kafka",
				TracesSamplerRatio: 0.1,
			},
			wantErr: "unsupported protocol",
		},
		{
			name: "ratio above 1 fails",
			cfg: Config{
				Endpoint:           "enterprise-collector:4317",
				Protocol:           "grpc",
				TracesSamplerRatio: 1.5,
			},
			wantErr: "traces_sampler_ratio must be in [0,1]",
		},
		{
			name: "ratio below 0 fails",
			cfg: Config{
				Endpoint:           "enterprise-collector:4317",
				Protocol:           "grpc",
				TracesSamplerRatio: -0.1,
			},
			wantErr: "traces_sampler_ratio must be in [0,1]",
		},
		{
			name: "sensitive header Authorization rejected",
			cfg: Config{
				Endpoint:           "enterprise-collector:4317",
				Protocol:           "grpc",
				TracesSamplerRatio: 0.1,
				Headers:            map[string]string{"Authorization": "Bearer x"},
			},
			wantErr: "sensitive header",
		},
		{
			name: "sensitive header authorization (lowercase) rejected",
			cfg: Config{
				Endpoint:           "enterprise-collector:4317",
				Protocol:           "grpc",
				TracesSamplerRatio: 0.1,
				Headers:            map[string]string{"authorization": "Bearer x"},
			},
			wantErr: "sensitive header",
		},
		{
			name: "sensitive header x-api-key rejected (mixed case)",
			cfg: Config{
				Endpoint:           "enterprise-collector:4317",
				Protocol:           "grpc",
				TracesSamplerRatio: 0.1,
				Headers:            map[string]string{"X-Api-Key": "secret"},
			},
			wantErr: "sensitive header",
		},
		{
			name: "http endpoint with path /v1/traces rejected",
			cfg: Config{
				Endpoint:           "http://collector:4318/v1/traces",
				Protocol:           "http/protobuf",
				TracesSamplerRatio: 0.1,
			},
			wantErr: "endpoint path",
		},
		{
			name: "http endpoint with trailing slash passes",
			cfg: Config{
				Endpoint:           "http://collector:4318/",
				Protocol:           "http/protobuf",
				TracesSamplerRatio: 0.1,
			},
			wantErr: "",
		},
		{
			name: "grpc endpoint with apparent path not rejected (grpc has no path concept)",
			cfg: Config{
				Endpoint:           "collector:4317",
				Protocol:           "grpc",
				TracesSamplerRatio: 0.1,
			},
			wantErr: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.cfg.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate: unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate: expected error containing %q, got nil", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Validate: error %q does not contain %q", err.Error(), tt.wantErr)
			}
		})
	}
}

func TestSetupFromConfig_InvalidConfig_ReturnsError(t *testing.T) {
	cleanup := saveOTelGlobals(t)
	t.Cleanup(cleanup)

	var obs Observability
	err := obs.SetupFromConfig("svc", "v1", Config{
		Endpoint:           "",
		Protocol:           "grpc",
		TracesSamplerRatio: 0.1,
	})
	if err == nil {
		t.Fatal("SetupFromConfig: expected error for empty endpoint, got nil")
	}
	if !strings.Contains(err.Error(), "endpoint is required") {
		t.Fatalf("SetupFromConfig: error %q does not mention endpoint requirement", err.Error())
	}

	if err := obs.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown after failed SetupFromConfig should be no-op: %v", err)
	}
}

func TestSetupFromConfig_UnsupportedProtocol_ReturnsError(t *testing.T) {
	cleanup := saveOTelGlobals(t)
	t.Cleanup(cleanup)

	var obs Observability
	err := obs.SetupFromConfig("svc", "v1", Config{
		Endpoint:           "enterprise-collector:4317",
		Protocol:           "kafka",
		TracesSamplerRatio: 0.1,
	})
	if err == nil {
		t.Fatal("SetupFromConfig: expected error for unsupported protocol, got nil")
	}
	if !strings.Contains(err.Error(), "unsupported protocol") {
		t.Fatalf("SetupFromConfig: error %q does not mention unsupported protocol", err.Error())
	}
	if err := obs.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown after failed SetupFromConfig should be no-op: %v", err)
	}
}

func TestShutdown_ZeroValue_IsSafe(t *testing.T) {
	t.Parallel()

	var obs Observability
	if err := obs.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown on zero-value Observability should be no-op: %v", err)
	}
}

func TestSetupFromConfig_InstallsLoggerProvider(t *testing.T) {
	cleanup := saveOTelGlobals(t)
	t.Cleanup(cleanup)

	prevLP := logglobal.GetLoggerProvider()

	var obs Observability
	err := obs.SetupFromConfig("svc", "v1", Config{
		Endpoint:           "enterprise-collector:4317",
		Protocol:           "grpc",
		TracesSamplerRatio: 1,
	})
	if err != nil {
		t.Fatalf("SetupFromConfig: unexpected error: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_ = obs.Shutdown(ctx)
	})

	if gotLP := logglobal.GetLoggerProvider(); gotLP == prevLP {
		t.Fatal("SetupFromConfig: LoggerProvider global was not replaced")
	}
	if gotTP := otel.GetTracerProvider(); gotTP == nil {
		t.Fatal("SetupFromConfig: TracerProvider not installed")
	}
}

func TestMergeHeaders_AuthHeaderOverridesCaseVariant(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		base       map[string]string
		authHeader string
	}{
		{
			name:       "lowercase authorization in base",
			base:       map[string]string{"authorization": "old"},
			authHeader: "Bearer new",
		},
		{
			name:       "mixed-case AUTHORIZATION in base",
			base:       map[string]string{"AUTHORIZATION": "old"},
			authHeader: "Bearer new",
		},
		{
			name:       "canonical Authorization in base",
			base:       map[string]string{"Authorization": "old"},
			authHeader: "Bearer new",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out := mergeHeaders(tc.base, tc.authHeader)
			if out == nil {
				t.Fatal("mergeHeaders returned nil; want non-nil map")
			}
			authCount := 0
			for k := range out {
				if strings.EqualFold(k, "Authorization") {
					authCount++
				}
			}
			if authCount != 1 {
				t.Fatalf("mergeHeaders: expected exactly 1 Authorization key, got %d (keys: %v)", authCount, keys(out))
			}
			if got := out["Authorization"]; got != tc.authHeader {
				t.Fatalf("mergeHeaders: canonical Authorization = %q, want %q", got, tc.authHeader)
			}
		})
	}
}

func TestMergeHeaders_PreservesNonAuthHeaders(t *testing.T) {
	t.Parallel()

	base := map[string]string{
		"X-Tenant": "tenant-a",
		"X-Env":    "prod",
	}
	out := mergeHeaders(base, "Bearer xyz")
	if out["X-Tenant"] != "tenant-a" {
		t.Fatalf("mergeHeaders dropped X-Tenant: got %q", out["X-Tenant"])
	}
	if out["X-Env"] != "prod" {
		t.Fatalf("mergeHeaders dropped X-Env: got %q", out["X-Env"])
	}
	if out["Authorization"] != "Bearer xyz" {
		t.Fatalf("mergeHeaders: Authorization = %q, want %q", out["Authorization"], "Bearer xyz")
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestSetupFromConfig_SingleUseGuard(t *testing.T) {
	cleanup := saveOTelGlobals(t)
	t.Cleanup(cleanup)

	cfg := Config{
		Endpoint:           "enterprise-collector:4317",
		Protocol:           "grpc",
		TracesSamplerRatio: 1,
	}

	var obs Observability
	if err := obs.SetupFromConfig("svc", "v1", cfg); err != nil {
		t.Fatalf("first SetupFromConfig: %v", err)
	}

	err := obs.SetupFromConfig("svc", "v1", cfg)
	if err == nil {
		t.Fatal("second SetupFromConfig without Shutdown: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "already initialized") {
		t.Fatalf("second SetupFromConfig error %q does not mention re-initialization", err.Error())
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_ = obs.Shutdown(shutdownCtx)

	if err := obs.SetupFromConfig("svc", "v1", cfg); err != nil {
		t.Fatalf("SetupFromConfig after Shutdown: expected fresh init to succeed, got %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_ = obs.Shutdown(ctx)
	})
}

func TestSetupFromConfig_FailureLeavesGlobalsUntouched(t *testing.T) {
	cleanup := saveOTelGlobals(t)
	t.Cleanup(cleanup)

	prevLP := logglobal.GetLoggerProvider()

	var obs Observability
	err := obs.SetupFromConfig("svc", "v1", Config{
		Endpoint:           "enterprise-collector:4317",
		Protocol:           "kafka",
		TracesSamplerRatio: 0.1,
	})
	if err == nil {
		t.Fatal("SetupFromConfig: expected error for unsupported protocol, got nil")
	}

	if gotLP := logglobal.GetLoggerProvider(); gotLP != prevLP {
		t.Fatal("SetupFromConfig: failed setup must not mutate the LoggerProvider global")
	}
	if err := obs.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown after failed SetupFromConfig should be no-op: %v", err)
	}
}
