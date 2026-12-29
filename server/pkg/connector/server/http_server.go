package server

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime"
	"time"

	"github.com/gin-gonic/gin"
	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
)

func server(config *config.Bootstrap) <-chan error {
	engine := newConnectorEngine(config)
	srv := &http.Server{
		Addr:    fmt.Sprintf(":%d", config.Server.ServerPort),
		Handler: engine,
	}

	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- fmt.Errorf("listen failed: %w", err)
			return
		}
		errCh <- nil
	}()

	return errCh
}

func newConnectorEngine(config *config.Bootstrap) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	engine := gin.New()
	engine.Use(ginTraceMiddleware(), slogLogger(), slogRecovery())
	engine.GET("/health", healthcheck)
	engine.POST("/ping", auth(config.Server), ping)
	v1runner := engine.Group("/v1/runner", auth(config.Server))
	v1runner.GET("/instances", listRunnerInstances(config))
	v1launch := engine.Group("v1/launch", auth(config.Server), launchRateLimitMiddleware(newConfiguredLaunchRateLimiter(config.Server)))
	{
		v1launch.POST("", StreamMiddleware(), launchHandler(config))
	}
	v1activation := engine.Group("/v1/activation", auth(config.Server))
	{
		// activate doubles as renew: it wakes a scaled-to-zero plugin and is also
		// called periodically while the plugin is actively serving.
		v1activation.POST("/activate", activateHandler(config))
	}
	return engine
}

// ginTraceMiddleware extracts or generates W3C trace context for Gin requests
func ginTraceMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		var tc *obstrace.TraceContext

		// Try to extract traceparent from request header
		traceparent := c.GetHeader(obstrace.TraceparentHeader)
		if traceparent != "" {
			parsed, err := obstrace.ParseTraceparent(traceparent)
			if err == nil {
				tc = parsed
			}
		}

		// If no valid trace context, generate new one
		if tc == nil {
			tc = obstrace.NewTraceContext()
		}

		// Store trace IDs in context
		ctx := c.Request.Context()
		ctx = obstrace.WithTraceID(ctx, tc.TraceID)
		ctx = obstrace.WithSpanID(ctx, tc.SpanID)
		c.Request = c.Request.WithContext(ctx)

		// Also store in Gin context for easy access
		c.Set("trace_id", tc.TraceID)
		c.Set("span_id", tc.SpanID)

		c.Next()
	}
}

// slogLogger returns a gin middleware that logs requests using slog
func slogLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		query := c.Request.URL.RawQuery

		c.Next()

		latency := time.Since(start)
		status := c.Writer.Status()

		// Get trace IDs from context
		traceID, _ := c.Get("trace_id")
		spanID, _ := c.Get("span_id")

		attrs := []any{
			"status", status,
			"method", c.Request.Method,
			"path", path,
			"latency", latency.String(),
			"client_ip", c.ClientIP(),
		}
		if traceID != nil {
			attrs = append(attrs, "trace_id", traceID)
		}
		if spanID != nil {
			attrs = append(attrs, "span_id", spanID)
		}
		if query != "" {
			attrs = append(attrs, "query", query)
		}
		if len(c.Errors) > 0 {
			attrs = append(attrs, "errors", c.Errors.String())
		}

		// Use context for logging so SchemaHandler can extract trace IDs
		ctx := c.Request.Context()
		if status >= 500 {
			slog.ErrorContext(ctx, "request failed", attrs...)
		} else if status >= 400 {
			slog.WarnContext(ctx, "request error", attrs...)
		} else {
			slog.InfoContext(ctx, "request completed", attrs...)
		}
	}
}

// slogRecovery returns a gin middleware that recovers from panics and logs using slog
func slogRecovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				// Get stack trace
				buf := make([]byte, 4096)
				n := runtime.Stack(buf, false)
				stackTrace := string(buf[:n])

				// Use context for logging so SchemaHandler can extract trace IDs
				ctx := c.Request.Context()
				slog.ErrorContext(ctx, "panic recovered",
					"error", fmt.Sprintf("%v", err),
					"path", c.Request.URL.Path,
					"method", c.Request.Method,
					"stack_trace", stackTrace,
				)
				c.AbortWithStatus(http.StatusInternalServerError)
			}
		}()
		c.Next()
	}
}
