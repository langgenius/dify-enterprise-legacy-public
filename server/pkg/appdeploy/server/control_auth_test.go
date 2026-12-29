package server

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/controltoken"
	"github.com/langgenius/dify-enterprise/pkg/util/jws"
)

const testSigningKey = "control-signing-key-for-tests"

type fakeTransport struct {
	transport.Transporter
	header transport.Header
}

func (t fakeTransport) Kind() transport.Kind            { return transport.KindHTTP }
func (t fakeTransport) Operation() string               { return "" }
func (t fakeTransport) RequestHeader() transport.Header { return t.header }

func serverCtx(authorization string) context.Context {
	h := transport.Header(headerCarrier{})
	if authorization != "" {
		h.Set("Authorization", authorization)
	}
	return transport.NewServerContext(context.Background(), fakeTransport{header: h})
}

type headerCarrier map[string][]string

func (c headerCarrier) Get(k string) string { return http.Header(c).Get(k) }
func (c headerCarrier) Set(k, v string)     { http.Header(c).Set(k, v) }
func (c headerCarrier) Add(k, v string)     { http.Header(c).Add(k, v) }
func (c headerCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	return keys
}
func (c headerCarrier) Values(k string) []string { return http.Header(c).Values(k) }

func TestControlTokenAuth_InjectsRunnerScopeOnValidToken(t *testing.T) {
	environmentID := uuid.New()
	signer := controltoken.NewSigner(controltoken.NewKeySet(controltoken.SigningKey(testSigningKey)))
	token, _, err := signer.IssueControlToken(controltoken.RunnerScope{EnvironmentID: environmentID, RunnerID: uuid.New()})
	if err != nil {
		t.Fatalf("IssueControlToken: %v", err)
	}
	mw := NewControlAuthMiddleware(biz.AppRunnerControlSigningKey(testSigningKey))

	var gotEnv uuid.UUID
	handler := mw.ControlTokenAuth()(func(ctx context.Context, _ any) (any, error) {
		if scope, ok := controltoken.RunnerScopeFromContext(ctx); ok {
			gotEnv = scope.EnvironmentID
		}
		return "ok", nil
	})

	resp, err := handler(serverCtx("Bearer "+token), nil)
	if err != nil {
		t.Fatalf("handler: unexpected error %v", err)
	}
	if resp != "ok" || gotEnv != environmentID {
		t.Fatalf("valid token: resp=%v injected env=%q want ok/%s", resp, gotEnv, environmentID)
	}
}

func TestControlTokenAuth_RejectsMissingAndInvalidToken(t *testing.T) {
	mw := NewControlAuthMiddleware(biz.AppRunnerControlSigningKey(testSigningKey))
	called := false
	handler := mw.ControlTokenAuth()(func(ctx context.Context, _ any) (any, error) {
		called = true
		return "ok", nil
	})

	tests := []struct {
		name string
		auth string
	}{
		{"missing header", ""},
		{"not bearer", "Basic abc"},
		{"garbage token", "Bearer not-a-jwt"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			called = false
			_, err := handler(serverCtx(tc.auth), nil)
			if !errors.IsUnauthorized(err) {
				t.Fatalf("%s: got err %v, want Unauthorized", tc.name, err)
			}
			if called {
				t.Fatalf("%s: handler must not be called on auth failure", tc.name)
			}
		})
	}
}

func TestControlTokenStreamAuthInjectsSharedAndIsolatedScope(t *testing.T) {
	signer := controltoken.NewSigner(controltoken.NewKeySet(controltoken.SigningKey(testSigningKey)))
	interceptor := NewControlAuthMiddleware(biz.AppRunnerControlSigningKey(testSigningKey)).ControlTokenStreamAuth()

	environmentID := uuid.New()
	tests := []struct {
		name  string
		scope controltoken.RunnerScope
	}{
		{
			name:  "shared",
			scope: controltoken.RunnerScope{EnvironmentID: environmentID, RunnerID: uuid.New()},
		},
		{
			name: "isolated",
			scope: controltoken.RunnerScope{
				TenantID:      uuid.New(),
				EnvironmentID: environmentID,
				RunnerID:      uuid.New(),
				DeploymentID:  uuid.New(),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token, _, err := signer.IssueControlToken(tt.scope)
			if err != nil {
				t.Fatalf("IssueControlToken: %v", err)
			}
			stream := &fakeServerStream{ctx: serverCtx("Bearer " + token)}
			var got *controltoken.RunnerScope
			err = interceptor(nil, stream, &grpc.StreamServerInfo{
				FullMethod: v1.RunnerControlService_FetchRevisionBundle_FullMethodName,
			}, func(_ any, stream grpc.ServerStream) error {
				got, _ = controltoken.RunnerScopeFromContext(stream.Context())
				return nil
			})
			if err != nil {
				t.Fatalf("interceptor: %v", err)
			}
			if got == nil || *got != tt.scope {
				t.Fatalf("injected scope = %#v, want %#v", got, tt.scope)
			}
		})
	}
}

func TestControlTokenStreamAuthRejectsMissingToken(t *testing.T) {
	interceptor := NewControlAuthMiddleware(biz.AppRunnerControlSigningKey(testSigningKey)).ControlTokenStreamAuth()
	called := false
	err := interceptor(nil, &fakeServerStream{ctx: serverCtx("")}, &grpc.StreamServerInfo{
		FullMethod: v1.RunnerControlService_FetchRevisionBundle_FullMethodName,
	}, func(_ any, _ grpc.ServerStream) error {
		called = true
		return nil
	})
	if !errors.IsUnauthorized(err) {
		t.Fatalf("got err %v, want Unauthorized", err)
	}
	if called {
		t.Fatal("handler must not be called when the bearer token is missing")
	}
}

func TestControlTokenStreamAuthRejectsInvalidScopeClaims(t *testing.T) {
	keySet, err := jws.NewKeySetFromSharedSecret(testSigningKey)
	if err != nil {
		t.Fatalf("NewKeySetFromSharedSecret: %v", err)
	}
	token, err := jws.Sign(keySet, jws.NewClaims(jws.AudAppRunnerControlToken, time.Minute, controltoken.Claims{
		Issuer:        "dify-enterprise",
		Subject:       "apprunner:runner-isolated",
		TenantID:      "tenant-1",
		EnvironmentID: "env-1",
		RunnerID:      "runner-isolated",
	}))
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	interceptor := NewControlAuthMiddleware(biz.AppRunnerControlSigningKey(testSigningKey)).ControlTokenStreamAuth()
	called := false
	err = interceptor(nil, &fakeServerStream{ctx: serverCtx("Bearer " + token)}, &grpc.StreamServerInfo{
		FullMethod: v1.RunnerControlService_FetchRevisionBundle_FullMethodName,
	}, func(_ any, _ grpc.ServerStream) error {
		called = true
		return nil
	})
	if !errors.IsUnauthorized(err) {
		t.Fatalf("got err %v, want Unauthorized", err)
	}
	if called {
		t.Fatal("handler must not be called for invalid isolated scope claims")
	}
}

type fakeServerStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *fakeServerStream) Context() context.Context { return s.ctx }

var _ middleware.Middleware = (*ControlAuthMiddleware)(nil).ControlTokenAuth()
