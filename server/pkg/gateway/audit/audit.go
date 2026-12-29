package audit

import (
	"bytes"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	auditevents "github.com/langgenius/dify-enterprise/pkg/audit/events"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
	"github.com/langgenius/dify-enterprise/pkg/gateway/logging"
	"github.com/langgenius/dify-enterprise/pkg/gateway/trace"
	"github.com/langgenius/dify-enterprise/pkg/util/mq"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

// maxAuditResponseBodySize caps the amount of response data captured for audits
// so we don't retain arbitrarily large payloads in memory.
const maxAuditResponseBodySize = 4096

func init() {
	caddy.RegisterModule(Middleware{})
	httpcaddyfile.RegisterHandlerDirective("dify_audit", parseCaddyfile)
}

type Middleware struct {
	Output     string `json:"output,omitempty"`
	ShardCount int    `json:"shardCount,omitempty"`
	worker     *mq.Producer
}

func (Middleware) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.dify_audit",
		New: func() caddy.Module { return new(Middleware) },
	}
}

func (m *Middleware) Provision(ctx caddy.Context) error {
	rdb, err := redisutil.NewClientFromDSNAuto(m.Output, false)
	if err != nil {
		return err
	}
	m.worker = &mq.Producer{
		MQ:         mq.NewRedisMQWithClient(rdb),
		ShardCount: m.ShardCount,
		Prefix:     auditevents.AuditMqKey,
	}
	return nil
}

type auditResponseWriter struct {
	*caddyhttp.ResponseWriterWrapper
	statusCode                 int
	body                       *bytes.Buffer
	request                    *http.Request
	reqBody                    []byte
	worker                     *mq.Producer
	triggerAudit               sync.Once
	sensitiveCredentialRequest bool
}

func (w *auditResponseWriter) WriteHeader(code int) {
	if w.statusCode == 0 {
		w.statusCode = code
	}
	w.ResponseWriterWrapper.WriteHeader(code)
}

func (w *auditResponseWriter) Write(b []byte) (int, error) {
	if w.statusCode == 0 {
		w.statusCode = http.StatusOK
	}

	// Accepted job IDs are needed for audit events. Directory searches and
	// credential names should never be copied into the audit queue.
	acceptedJob := w.statusCode == http.StatusAccepted && w.request.Method == http.MethodPost
	if (!w.sensitiveCredentialRequest || acceptedJob) && w.body.Len() < maxAuditResponseBodySize {
		needed := maxAuditResponseBodySize - w.body.Len()
		if len(b) > needed {
			w.body.Write(b[:needed])
		} else {
			w.body.Write(b)
		}
	}

	return w.ResponseWriterWrapper.Write(b)
}

func extractAccessToken(r *http.Request) string {
	// Try __Host-access_token first (secure cookie)
	if cookie, err := r.Cookie("__Host-access_token"); err == nil {
		return cookie.Value
	}
	// Fall back to access_token (non-secure cookie)
	if cookie, err := r.Cookie("access_token"); err == nil {
		return cookie.Value
	}
	// Fall back to Authorization header for backward compatibility
	authHeader := r.Header.Get("Authorization")
	if authHeader != "" {
		token := strings.TrimPrefix(authHeader, "Bearer ")
		if token != authHeader {
			return token
		}
	}
	return ""
}

func (w *auditResponseWriter) doAudit() {
	go func() {
		if !DefaultChain.Exec(w.request) {
			return
		}

		// Get trace IDs for logging
		traceID := trace.GetTraceID(w.request)
		spanID := trace.GetSpanID(w.request)

		jwtToken := extractAccessToken(w.request)
		var difyJwtToken *utils.DifyJWT
		var err error
		if jwtToken != "" {
			difyJwtToken, err = utils.ParseDifyJWTToken(jwtToken)
			if err != nil {
				logging.Logger.Info("jwtToken parse failed", "error", err, "trace_id", traceID, "span_id", spanID)
			}
		}

		query := ""
		if !w.sensitiveCredentialRequest {
			query = w.request.URL.RawQuery
		}
		auditEntry := &auditevents.AuditEntryV1{
			Method:     w.request.Method,
			Path:       w.request.URL.Path,
			Query:      query,
			Request:    w.reqBody,
			Response:   w.body.Bytes(),
			StatusCode: w.statusCode,
			UserId: func() string {
				if difyJwtToken != nil {
					return difyJwtToken.UserID
				}
				return ""
			}(),
			UserName: func() string {
				if difyJwtToken == nil {
					// Used for API Key Operations, DO NOT CHANGE THIS
					return strings.TrimPrefix(jwtToken, "Bearer ")
				}
				return ""
			}(),
			Timestamp: time.Now().Unix(),
			ClientIP:  clientIP(w.request),
		}
		val, err := auditEntry.Marshal()
		if err != nil {
			logging.Logger.Error("failed to marshal audit entry", "error", err, "trace_id", traceID, "span_id", spanID)
			return
		}
		err = w.worker.Push(val)
		if err != nil {
			logging.Logger.Error("push audit to redis failed", "error", err, "trace_id", traceID, "span_id", spanID)
		}
	}()
}

func (m *Middleware) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	// Get trace IDs for logging
	traceID := trace.GetTraceID(r)
	spanID := trace.GetSpanID(r)

	sensitive := isSensitiveCredentialRequest(r)
	var reqBody []byte
	if !sensitive && r.Body != nil {
		var err error
		reqBody, err = io.ReadAll(r.Body)
		if err != nil {
			logging.Logger.Error("read request body failed", "error", err, "trace_id", traceID, "span_id", spanID)
			return err
		}
		if err := r.Body.Close(); err != nil {
			logging.Logger.Error("close request body failed", "error", err, "trace_id", traceID, "span_id", spanID)
		}
		r.Body = io.NopCloser(bytes.NewReader(reqBody))
	}

	rw := &auditResponseWriter{
		ResponseWriterWrapper:      &caddyhttp.ResponseWriterWrapper{ResponseWriter: w},
		statusCode:                 0,
		body:                       new(bytes.Buffer),
		request:                    r,
		reqBody:                    reqBody,
		sensitiveCredentialRequest: sensitive,
		worker:                     m.worker,
	}

	err := next.ServeHTTP(rw, r)

	rw.triggerAudit.Do(rw.doAudit)

	return err
}

func (m *Middleware) UnmarshalCaddyfile(d *caddyfile.Dispenser) error {
	for d.Next() {
		args := d.RemainingArgs()
		if len(args) != 2 {
			return d.ArgErr()
		}
		m.Output = args[0]
		count, err := strconv.Atoi(args[1])
		if err != nil || count <= 0 {
			return d.Errf("invalid shard count: %s", args[1])
		}
		m.ShardCount = count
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

func isSensitiveCredentialRequest(r *http.Request) bool {
	switch path.Clean(r.URL.Path) {
	case "/admin-api/v1/credentials":
		return r.Method == http.MethodGet
	case "/admin-api/v1/model-credential-jobs", "/admin-api/v1/tool-credential-jobs":
		return r.Method == http.MethodPost
	default:
		return false
	}
}
