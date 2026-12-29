package server

import (
	"context"
	"net/http"
	"time"

	"github.com/go-kratos/kratos/v3/transport"
	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
	"github.com/langgenius/dify-enterprise/pkg/difyapi"
)

const tracerScope = "github.com/langgenius/dify-enterprise/pkg/app-runner"

func runtimeMetricsFilter(runner *apprunner.Runner) kratoshttp.FilterFunc {
	tracer := otel.Tracer(tracerScope)
	propagator := otel.GetTextMapPropagator()

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			recorder := &statusRecorder{ResponseWriter: w}
			path := req.URL.Path
			if tr, ok := transport.FromServerContext(req.Context()); ok && tr.Operation() != "" {
				path = tr.Operation()
			}

			ctx := req.Context()
			span := trace.SpanFromContext(context.Background())
			if runner.RuntimeSignalsEnabled() {
				ctx = propagator.Extract(ctx, propagation.HeaderCarrier(req.Header))
				ctx, span = tracer.Start(ctx, "apprunner.http",
					trace.WithSpanKind(trace.SpanKindServer),
					trace.WithAttributes(
						semconv.HTTPRoute(path),
						semconv.HTTPRequestMethodKey.String(req.Method),
						attribute.String("dify.trace_id", req.Header.Get(headerRuntimeRequestID)),
					),
				)
			}
			defer span.End()

			ctx, responseMode := contextWithResponseMode(ctx)

			start := time.Now()
			next.ServeHTTP(recorder, req.WithContext(ctx))

			status := recorder.StatusCode()
			span.SetAttributes(semconv.HTTPResponseStatusCode(status))
			if status >= 500 {
				span.SetStatus(codes.Error, http.StatusText(status))
			}
			runner.Metrics().ObserveRequest(ctx, path, req.Method, status, time.Since(start), responseMode.get())
		})
	}
}

// The run route serves both modes and only the handler, having read the request
// body, knows which one it took. The filter observes after the handler returns,
// so a pointer placed in the context ahead of it is the seam.
type responseMode struct{ mode string }

type responseModeKey struct{}

func contextWithResponseMode(ctx context.Context) (context.Context, *responseMode) {
	mode := &responseMode{}
	return context.WithValue(ctx, responseModeKey{}, mode), mode
}

func recordResponseMode(ctx context.Context, mode string) {
	recorded, ok := ctx.Value(responseModeKey{}).(*responseMode)
	if !ok {
		return
	}
	recorded.mode = mode
}

func (m *responseMode) get() string {
	if m == nil {
		return ""
	}
	return m.mode
}

type statusRecorder struct {
	http.ResponseWriter
	statusCode int
}

func (w *statusRecorder) WriteHeader(statusCode int) {
	if w.statusCode != 0 {
		return
	}
	w.statusCode = statusCode
	w.ResponseWriter.WriteHeader(statusCode)
}

func (w *statusRecorder) Write(data []byte) (int, error) {
	if w.statusCode == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(data)
}

func (w *statusRecorder) StatusCode() int {
	if w.statusCode == 0 {
		return http.StatusOK
	}
	return w.statusCode
}

func (w *statusRecorder) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

type responseWriterUnwrapper interface {
	Unwrap() http.ResponseWriter
}

func responseSupportsFlush(w http.ResponseWriter) bool {
	for w != nil {
		if _, ok := w.(http.Flusher); ok {
			return true
		}
		unwrapper, ok := w.(responseWriterUnwrapper)
		if !ok {
			return false
		}
		next := unwrapper.Unwrap()
		if next == nil || next == w {
			return false
		}
		w = next
	}
	return false
}

// requireTrustedIdentity verifies the gateway-signed runtime identity and injects
// the verified claims into the request context. Without this gate the run
// endpoints would trust raw, unsigned headers from anyone who can reach the pod.
func requireTrustedIdentity(verifier *runtimeidentity.Verifier) kratoshttp.FilterFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			identity, err := verifier.Verify(req.Header.Get(runtimeidentity.Header))
			if err != nil {
				// A generic 401 avoids leaking which check failed.
				_ = difyapi.WriteError(w, http.StatusUnauthorized,
					"trust_signature_invalid", "untrusted runtime request")
				return
			}
			ctx := runtimeidentity.ContextWithIdentity(req.Context(), identity)
			next.ServeHTTP(w, req.WithContext(ctx))
		})
	}
}
