package server

import (
	"fmt"
	"net/http"
	"net/http/pprof"
	"time"

	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/app-runner-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
)

const (
	headerRuntimeRequestID = "X-Dify-Runtime-Request-Id"
	difyPingInterval       = 10 * time.Second
	streamWriteTimeout     = 30 * time.Second

	// requestBodyMaxBytes stays well under the 16MiB IPC frame cap so an accepted
	// body can never by itself produce an oversize frame.
	requestBodyMaxBytes = 8 << 20
)

func NewRuntimeHTTPServer(cfg *conf.Server, runner *apprunner.Runner) (*kratoshttp.Server, error) {
	// Kratos falls back to http.DefaultServeMux for both, which the debug
	// server's net/http/pprof import has registered the profile endpoints on:
	// left alone, the runtime port serves profiles to anyone who can reach it and
	// answers every other stray path in plain text.
	opts := []kratoshttp.ServerOption{
		kratoshttp.Address(cfg.GetRuntimeListenAddr()),
		kratoshttp.Timeout(0),
		kratoshttp.NotFoundHandler(errorHandler(http.StatusNotFound, "not_found", notFoundMessage)),
		kratoshttp.MethodNotAllowedHandler(
			errorHandler(http.StatusMethodNotAllowed, "method_not_allowed", methodNotAllowedMessage)),
	}
	srv := kratoshttp.NewServer(opts...)

	runtimeVerifier, err := runtimeidentity.NewVerifier(cfg.GetControlPlane().GetInnerSecret())
	if err != nil {
		return nil, fmt.Errorf("create runtime identity verifier: %w", err)
	}
	trustGate := requireTrustedIdentity(runtimeVerifier)

	r := srv.Route("/", runtimeMetricsFilter(runner))
	r.GET("/healthz", healthzHandler(runner))
	r.GET("/readyz", readyzHandler(runner))
	r.POST("/v1/workflows/run", runWorkflowHandler(runner, apprunner.ResponseModeBlocking), trustGate)
	r.POST("/v1/workflows/tasks/{task_id}/stop", stopWorkflowHandler(runner), trustGate)
	r.POST("/v1/chat-messages", runChatMessageHandler(runner, apprunner.ResponseModeBlocking), trustGate)
	r.POST("/v1/chat-messages/{task_id}/stop", stopWorkflowHandler(runner), trustGate)
	return srv, nil
}

func NewDebugHTTPServer(cfg *conf.Server, runner *apprunner.DebugRunner) *kratoshttp.Server {
	opts := []kratoshttp.ServerOption{
		kratoshttp.Address(cfg.GetDebugListenAddr()),
		kratoshttp.Timeout(0),
	}
	srv := kratoshttp.NewServer(opts...)
	r := srv.Route("/", runtimeMetricsFilter(runner.Runner))
	r.GET("/v1/runtime/debug/revisions", listRevisionsHandler(runner))
	r.POST("/v1/runtime/debug/revisions/load", loadRevisionHandler(runner))
	r.POST("/v1/runtime/debug/revisions/unload", unloadRevisionHandler(runner))
	r.POST("/v1/runtime/debug/revisions/{revision_id}/run", runDebugWorkflowHandler(runner))

	srv.HandlePrefix("/debug/pprof/cmdline", http.HandlerFunc(pprof.Cmdline))
	srv.HandlePrefix("/debug/pprof/profile", http.HandlerFunc(pprof.Profile))
	srv.HandlePrefix("/debug/pprof/symbol", http.HandlerFunc(pprof.Symbol))
	srv.HandlePrefix("/debug/pprof/trace", http.HandlerFunc(pprof.Trace))
	srv.HandlePrefix("/debug/pprof/", http.HandlerFunc(pprof.Index))
	return srv
}
