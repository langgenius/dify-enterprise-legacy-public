// Package humaninput owns the Dashboard principal and audit interception boundary.
package humaninput

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	kerrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"
	jwt "github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/account"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/auth/jwtctx"
	hi "github.com/langgenius/dify-enterprise/pkg/difyclient/humaninput"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	eeerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
)

const auditWriteTimeout = time.Second

type Outcome string

const (
	Started   Outcome = "started"
	Succeeded Outcome = "succeeded"
	Rejected  Outcome = "rejected"
	Unknown   Outcome = "unknown"
)

// AuditEvent deliberately has no payload, error text, credentials, or user PII.
// A failed/unknown command may already have committed in Dify.
type AuditEvent struct {
	ActorID         string
	Operation       string
	OperationID     string
	CorrelationID   string
	ChannelID       hi.ChannelId
	ResultChannelID hi.ChannelId
	ContactID       hi.ContactId
	IdentityID      hi.IdentityId
	RunID           string
	StartedAt       time.Time
	FinishedAt      time.Time
	Outcome         Outcome
	HTTPStatus      int
	Reason          string
}
type AuditRecorder interface {
	Record(context.Context, AuditEvent) error
}
type NoopAuditRecorder struct{}

func (NoopAuditRecorder) Record(context.Context, AuditEvent) error { return nil }
func NewNoopAuditRecorder() AuditRecorder                          { return NoopAuditRecorder{} }

type actorKey struct{}

func ActorID(ctx context.Context) string { id, _ := ctx.Value(actorKey{}).(string); return id }

type Middleware struct {
	users  biz.UserRepo
	audit  AuditRecorder
	logger *slog.Logger
}

func NewMiddleware(users biz.UserRepo, audit AuditRecorder, logger *slog.Logger) *Middleware {
	return &Middleware{users: users, audit: audit, logger: logger}
}

func Matcher(_ context.Context, operation string) bool {
	switch operation {
	case v1.OperationEnterpriseIMChannelListIMChannelProviders, v1.OperationEnterpriseIMChannelListIMChannels, v1.OperationEnterpriseIMChannelGetIMChannel,
		v1.OperationEnterpriseIMChannelCreateIMChannel, v1.OperationEnterpriseIMChannelUpdateIMChannel, v1.OperationEnterpriseIMChannelDeleteIMChannel, v1.OperationEnterpriseIMChannelReplaceIMChannel, v1.OperationEnterpriseIMChannelTestIMChannel, v1.OperationEnterpriseIMChannelTestSavedIMChannel,
		v1.OperationEnterpriseContactGetContact, v1.OperationEnterpriseContactListIMIdentities, v1.OperationEnterpriseContactSetContactIMBinding, v1.OperationEnterpriseContactDeleteContactIMBinding,
		v1.OperationEnterpriseIMSyncCreateIMSyncRun, v1.OperationEnterpriseIMSyncGetLatestIMSyncRun, v1.OperationEnterpriseIMSyncListLatestIMSyncRunResults:
		return true
	default:
		return false
	}
}

// Wrap runs after Dashboard JWT/session/MFA/license checks. sys_users is the
// existing enterprise-administrator directory, separate from Dify Accounts.
func (m *Middleware) Wrap() middleware.Middleware {
	return func(next middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (reply any, err error) {
			id := dashboardUserID(ctx)
			if id == "" {
				return nil, eeerrors.ErrorUserUnauthenticated
			}
			user, lookupErr := m.users.FindUserByID(ctx, id)
			if lookupErr != nil || user == nil || user.Status == account.MemberStatusBanned.String() {
				return nil, eeerrors.ErrorUserUnauthenticated
			}
			ctx = context.WithValue(ctx, actorKey{}, user.ID)
			operation := ""
			if tr, ok := transport.FromServerContext(ctx); ok {
				operation = tr.Operation()
			}
			correlation := obstrace.TraceIDFromContext(ctx)
			if correlation == "" {
				correlation = uuid.NewString()
			}
			event := AuditEvent{ActorID: user.ID, Operation: operation, OperationID: uuid.NewString(), CorrelationID: correlation, StartedAt: time.Now().UTC(), Outcome: Started}
			if tr, ok := transport.FromServerContext(ctx); ok {
				tr.ReplyHeader().Set("X-Operation-ID", event.OperationID)
				tr.ReplyHeader().Set("X-Correlation-ID", event.CorrelationID)
			}
			audited := auditTarget(req, &event)
			if audited {
				m.record(ctx, event)
			}
			defer func() {
				// Record a handler panic as an unknown audit outcome.
				if recover() != nil {
					reply = nil
					err = eeerrors.ErrorInternal
				}
				if !audited {
					return
				}
				event.FinishedAt = time.Now().UTC()
				event.Outcome = Succeeded
				event.HTTPStatus = http.StatusOK
				if err != nil {
					failure := kerrors.FromError(err)
					event.HTTPStatus = int(failure.Code)
					event.Reason = failure.Reason
					event.Outcome = Rejected
					if failure.Code >= http.StatusInternalServerError {
						event.Outcome = Unknown
					}
				}
				switch result := reply.(type) {
				case *v1.IMChannel:
					if result != nil {
						event.ResultChannelID = hi.ChannelId(result.Id)
					}
				case *v1.CreateIMSyncRunResponse:
					if result != nil && result.Run != nil {
						event.RunID = result.Run.Id
					}
				}
				finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), auditWriteTimeout)
				defer cancel()
				m.record(finishCtx, event)
			}()
			return next(ctx, req)
		}
	}
}
func (m *Middleware) record(ctx context.Context, event AuditEvent) {
	if err := m.audit.Record(ctx, event); err != nil {
		// An optional recorder failure must not replay or invalidate a Dify command.
		m.logger.ErrorContext(ctx, "Human Input audit recorder failed", "operation", event.Operation, "operation_id", event.OperationID)
	}
}
func dashboardUserID(ctx context.Context) string {
	claims, ok := jwtctx.FromContext(ctx)
	if !ok {
		return ""
	}
	switch claims := claims.(type) {
	case *auth.EnterpriseClaims:
		return claims.UserID
	case *jwt.MapClaims:
		id, _ := (*claims)[auth.ClaimsKeyUserID].(string)
		return id
	default:
		return ""
	}
}
func auditTarget(req any, event *AuditEvent) bool {
	switch req := req.(type) {
	case *v1.CreateIMChannelRequest, *v1.CreateIMSyncRunRequest:
		return true
	case *v1.UpdateIMChannelRequest:
		event.ChannelID = hi.ChannelId(req.ChannelId)
	case *v1.DeleteIMChannelRequest:
		event.ChannelID = hi.ChannelId(req.ChannelId)
	case *v1.ReplaceIMChannelRequest:
		event.ChannelID = hi.ChannelId(req.ChannelId)
	case *v1.SetContactIMBindingRequest:
		event.ContactID = hi.ContactId(req.ContactId)
		event.IdentityID = hi.IdentityId(req.IdentityId)
	case *v1.DeleteContactIMBindingRequest:
		event.ContactID = hi.ContactId(req.ContactId)
	default:
		return false
	}
	return true
}
