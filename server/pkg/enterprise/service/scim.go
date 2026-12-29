package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/elimity-com/scim"
	"github.com/elimity-com/scim/errors"
	"github.com/elimity-com/scim/optional"
	"github.com/elimity-com/scim/schema"
	khttp "github.com/go-kratos/kratos/v3/transport/http"
	pb "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	maxResults        = 100
	maxBodyBufferSize = 32 * 1024 // 32K
)

type SCIMService struct {
	pb.UnimplementedSCIMProvisioningServer
	uc     *biz.SCIMUsecase
	uuc    *biz.SCIMUserUsecase
	guc    *biz.SCIMGroupUsecase
	logger *slog.Logger
}

func NewSCIMService(
	uc *biz.SCIMUsecase,
	uuc *biz.SCIMUserUsecase,
	guc *biz.SCIMGroupUsecase,
	logger *slog.Logger,
) *SCIMService {
	return &SCIMService{
		uc:     uc,
		uuc:    uuc,
		guc:    guc,
		logger: logger,
	}
}

func (s *SCIMService) GetSettings(ctx context.Context, _ *emptypb.Empty) (*pb.ScimSettings, error) {
	cfg, err := s.uc.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	var lastSCIMSyncAt *timestamppb.Timestamp
	at, err := s.uc.GetLastSyncAt(ctx)
	if err != nil {
		return nil, err
	}
	if at.IsZero() {
		lastSCIMSyncAt = nil
	} else {
		lastSCIMSyncAt = timestamppb.New(at)
	}

	return &pb.ScimSettings{
		Enabled:      cfg.Enabled,
		LastSyncTime: lastSCIMSyncAt,
	}, nil
}

func (s *SCIMService) UpdateSettings(ctx context.Context, req *pb.ScimSettings) (*pb.ScimSettings, error) {
	settings := &sysconf.ScimSettings{
		Enabled: req.Enabled,
	}
	updated, err := s.uc.UpdateSettings(ctx, settings)
	if err != nil {
		return nil, err
	}
	var lastSCIMSyncAt *timestamppb.Timestamp
	at, err := s.uc.GetLastSyncAt(ctx)
	if err != nil {
		return nil, err
	}
	if at.IsZero() {
		lastSCIMSyncAt = nil
	} else {
		lastSCIMSyncAt = timestamppb.New(at)
	}
	return &pb.ScimSettings{
		Enabled:      updated.Enabled,
		LastSyncTime: lastSCIMSyncAt,
	}, nil
}

func (s *SCIMService) CreateBearerToken(ctx context.Context, req *emptypb.Empty) (*pb.CreateBearerTokenResponse, error) {
	token, err := s.uc.CreateBearerToken(ctx)
	if err != nil {
		return nil, err
	}
	return &pb.CreateBearerTokenResponse{
		Token: token,
	}, nil
}

func (s *SCIMService) GetBearerToken(ctx context.Context, req *emptypb.Empty) (*pb.GetBearerTokenResponse, error) {
	token, err := s.uc.GetBearerToken(ctx)
	if err != nil {
		return nil, err
	}
	return &pb.GetBearerTokenResponse{
		MaskedToken: token,
	}, nil
}

func (s *SCIMService) DeleteBearerToken(ctx context.Context, empty *emptypb.Empty) (*emptypb.Empty, error) {
	err := s.uc.DeleteBearerToken(ctx)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *SCIMService) RegisterSCIM(
	srv *khttp.Server,
	logger *slog.Logger,

) {
	config := scim.ServiceProviderConfig{
		DocumentationURI: optional.NewString("https://dify.ai"),
		MaxResults:       maxResults,
	}

	// SetAllowStringValues sets whether string values are allowed.
	// If enabled, string values are allowed for booleans, integer and decimal attributes.
	// NOTE: This is NOT a standard SCIM behaviour, and should only be used for compatibility with non-compliant SCIM
	// clients, such as the one provided by Microsoft Azure.
	schema.SetAllowStringValues(true)

	// RFC: https://tools.ietf.org/html/rfc7643#section-4.1
	userSchema := schema.Schema{
		ID:          "urn:ietf:params:scim:schemas:core:2.0:User",
		Name:        optional.NewString("User"),
		Description: optional.NewString("SCIM User"),
		Attributes: []schema.CoreAttribute{
			schema.SimpleCoreAttribute(schema.SimpleStringParams(schema.StringParams{
				Name:       "userName",
				Required:   true,
				Uniqueness: schema.AttributeUniquenessServer(),
			})),
			schema.SimpleCoreAttribute(schema.SimpleStringParams(schema.StringParams{
				Name:     "displayName",
				Required: true,
			})),
			schema.SimpleCoreAttribute(schema.SimpleBooleanParams(schema.BooleanParams{
				Description: optional.NewString("A Boolean value indicating the User's administrative status."),
				Name:        "active",
			})),
		},
	}

	// RFC: https://tools.ietf.org/html/rfc7643#section-4.2
	groupSchema := schema.Schema{
		ID:          "urn:ietf:params:scim:schemas:core:2.0:Group",
		Name:        optional.NewString("Group"),
		Description: optional.NewString("SCIM Group"),
		Attributes: []schema.CoreAttribute{
			schema.SimpleCoreAttribute(schema.SimpleStringParams(schema.StringParams{
				Description: optional.NewString("A human-readable name for the Group. REQUIRED."),
				Name:        "displayName",
				Required:    true,
				Uniqueness:  schema.AttributeUniquenessServer(),
				Mutability:  schema.AttributeMutabilityReadWrite(),
			})),
			schema.ComplexCoreAttribute(schema.ComplexParams{
				Description: optional.NewString("A list of members of the Group."),
				MultiValued: true,
				Name:        "members",
				SubAttributes: []schema.SimpleParams{
					schema.SimpleStringParams(schema.StringParams{
						Description: optional.NewString("Identifier of the member of this Group."),
						Mutability:  schema.AttributeMutabilityImmutable(),
						Name:        "value",
					}),
					schema.SimpleReferenceParams(schema.ReferenceParams{
						Description:    optional.NewString("The URI corresponding to a SCIM resource that is a member of this Group."),
						Mutability:     schema.AttributeMutabilityImmutable(),
						Name:           "$ref",
						ReferenceTypes: []schema.AttributeReferenceType{"User"},
					}),
					schema.SimpleStringParams(schema.StringParams{
						CanonicalValues: []string{"User"},
						Description:     optional.NewString("A label indicating the type of resource, e.g., 'User' or 'Group'."),
						Mutability:      schema.AttributeMutabilityImmutable(),
						Name:            "type",
					}),
				},
			}),
		},
	}

	scimLogger := s.logger

	resourceTypes := []scim.ResourceType{
		{
			ID:          optional.NewString("User"),
			Name:        "User",
			Endpoint:    "/Users",
			Description: optional.NewString("User Account"),
			Schema:      userSchema,
			Handler:     NewUserHandler(s.uuc, scimLogger),
		},
		{
			ID:          optional.NewString("Group"),
			Name:        "Group",
			Endpoint:    "/Groups",
			Description: optional.NewString("Group"),
			Schema:      groupSchema,
			Handler:     NewGroupHandler(s.guc, scimLogger),
		},
	}

	serverArgs := &scim.ServerArgs{
		ServiceProviderConfig: &config,
		ResourceTypes:         resourceTypes,
	}

	serverOpts := []scim.ServerOption{
		scim.WithLogger(&scimErrorLogger{logger: scimLogger}),
	}

	server, err := scim.NewServer(serverArgs, serverOpts...)
	if err != nil {
		panic(err)
	}

	applyMiddleware := func(prefix string, server http.Handler) http.Handler {
		handler := http.StripPrefix(prefix, server)
		handler = SCIMSyncTimeMiddleware(s.uc, handler)
		handler = SCIMAuthMiddleware(s.uc, scimLogger, handler)
		handler = SCIMEnabledMiddleware(s.uc, scimLogger, handler)
		handler = SCIMLoggingMiddleware(scimLogger, handler)
		handler = SCIMTraceMiddleware(handler)
		handler = RemoveTrailingSlashMiddleware(handler)
		return handler
	}

	srv.HandlePrefix(
		"/scim/v2/",
		applyMiddleware("/scim/v2", server),
	)
}

func errorHandler(ctx context.Context, w http.ResponseWriter, logger *slog.Logger, detail string, status int) {
	scimErr := errors.ScimError{
		Status: status,
		Detail: detail,
	}
	raw, err := json.Marshal(scimErr)
	if err != nil {
		logger.ErrorContext(ctx, "failed marshaling scim error", "scimError", scimErr, "error", err)
		return
	}

	w.Header().Set("Content-Type", "application/scim+json")
	w.WriteHeader(scimErr.Status)
	_, err = w.Write(raw)
	if err != nil {
		logger.ErrorContext(ctx, "failed writing scim error", "scimError", scimErr, "error", err)
	}
}

type scimErrorLogger struct {
	logger *slog.Logger
}

var _ scim.Logger = &scimErrorLogger{}

func (l *scimErrorLogger) Error(args ...any) {
	l.logger.Error("scim error", "details", fmt.Sprint(args...))
}

func RemoveTrailingSlashMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// only remove trailing slash if the path is not the root path
		if r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/") {
			r.URL.Path = strings.TrimSuffix(r.URL.Path, "/")
		}
		next.ServeHTTP(w, r)
	})
}

// SCIMTraceMiddleware generates trace_id and span_id for SCIM requests.
// Since IdPs (Okta, Azure AD, etc.) don't send W3C traceparent headers,
// we always generate new trace context for internal log correlation.
func SCIMTraceMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		tc := obstrace.NewTraceContext()
		ctx = obstrace.WithTraceID(ctx, tc.TraceID)
		ctx = obstrace.WithSpanID(ctx, tc.SpanID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// SCIMAuthMiddleware is a middleware that checks the SCIM token is valid
func SCIMAuthMiddleware(uc *biz.SCIMUsecase, logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			errorHandler(ctx, w, logger, "Authorization header is missing", http.StatusUnauthorized)
			return
		}
		tokenParts := strings.SplitN(authHeader, " ", 2)
		if len(tokenParts) < 2 || !strings.EqualFold(tokenParts[0], "Bearer") {
			errorHandler(ctx, w, logger, "Invalid authorization format", http.StatusUnauthorized)
			return
		}
		providedToken := strings.TrimSpace(tokenParts[1])
		valid, err := uc.VerifyScimToken(ctx, providedToken)
		if err != nil {
			errorHandler(ctx, w, logger, "Failed to verify SCIM token", http.StatusInternalServerError)
			return
		}
		if !valid {
			errorHandler(ctx, w, logger, "Invalid SCIM token", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// SCIMSyncTimeMiddleware records lastScimSyncAt
func SCIMSyncTimeMiddleware(uc *biz.SCIMUsecase, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		err := uc.UpdateLastSyncAt(ctx, time.Now().UTC())
		if err != nil {
			return
		}
		next.ServeHTTP(w, r)
	})
}

// SCIMEnabledMiddleware checks if SCIM is enabled
func SCIMEnabledMiddleware(uc *biz.SCIMUsecase, logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		enabled, err := uc.IsScimEnabled(ctx)
		if err != nil {
			errorHandler(ctx, w, logger, "Failed to check SCIM status", http.StatusInternalServerError)
			return
		}
		if !enabled {
			errorHandler(ctx, w, logger, "SCIM is not enabled", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// SCIMLoggingMiddleware logs detailed information for each SCIM request
func SCIMLoggingMiddleware(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()

		// Use multiResponseWriter to capture response content and status code
		multi := newMultiResponseWriter(w)

		// Serve the request
		next.ServeHTTP(multi, r)

		// Determine response details based on status code
		var responseDetail string
		if multi.statusCode >= 400 {
			// Try to parse SCIM error
			var parsedScimError errors.ScimError
			if err := json.Unmarshal(multi.body.Bytes(), &parsedScimError); err == nil {
				responseDetail = parsedScimError.Detail
			} else if multi.body.Len() > 0 {
				// Extract partial response content as error details
				maxLen := 200 // Limit error info length in logs
				if multi.body.Len() <= maxLen {
					responseDetail = multi.body.String()
				} else {
					responseDetail = multi.body.String()[:maxLen] + "..."
				}
			}

			logger.ErrorContext(ctx, "scim request failed",
				"method", r.Method, "path", r.URL.Path, "status", multi.statusCode, "detail", responseDetail)
		} else {
			logger.InfoContext(ctx, "scim request",
				"method", r.Method, "path", r.URL.Path, "status", multi.statusCode)
		}
	})
}

// multiResponseWriter captures both the status code and response body
type multiResponseWriter struct {
	body       *bytes.Buffer
	resp       http.ResponseWriter
	multi      io.Writer
	statusCode int
}

// newMultiResponseWriter creates a writer that duplicates writes to both the response and a buffer
func newMultiResponseWriter(resp http.ResponseWriter) *multiResponseWriter {
	body := &bytes.Buffer{}
	multi := io.MultiWriter(body, resp)
	return &multiResponseWriter{
		body:  body,
		resp:  resp,
		multi: multi,
	}
}

// multiResponseWriter implements http.ResponseWriter
// https://golang.org/pkg/net/http/#ResponseWriter
var _ http.ResponseWriter = &multiResponseWriter{}

// Header returns the response headers
func (w *multiResponseWriter) Header() http.Header {
	return w.resp.Header()
}

// Write writes the data to both the response and buffer
func (w *multiResponseWriter) Write(b []byte) (int, error) {
	// Prevent buffer overflow
	if w.body.Len()+len(b) > maxBodyBufferSize {
		return w.resp.Write(b)
	}
	return w.multi.Write(b)
}

// WriteHeader captures the status code and writes it to the response
func (w *multiResponseWriter) WriteHeader(statusCode int) {
	w.resp.WriteHeader(statusCode)
	w.statusCode = statusCode
}
