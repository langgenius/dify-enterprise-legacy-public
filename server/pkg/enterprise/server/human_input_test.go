package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/go-kratos/kratos/contrib/encoding/json/v3"
	"github.com/go-kratos/kratos/v3/middleware/selector"
	khttp "github.com/go-kratos/kratos/v3/transport/http"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	hi "github.com/langgenius/dify-enterprise/pkg/difyclient/humaninput"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	eeerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	hiauth "github.com/langgenius/dify-enterprise/pkg/enterprise/humaninput"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/service"
	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

const hitlBase = "/v1/dashboard/api/integrations/im"
const hitlChannel = `{"id":"channel-1","provider":"feishu","status":"connected","status_description":"","display_identifier":"app","config_version":"opaque-version","webhook_url":null,"created_at":1,"updated_at":2}`
const hitlConfig = `{"provider":"feishu","app_id":"app","app_secret":{"type":"redacted"},"verification_token":null,"encrypt_key":{"type":"redacted"}}`
const hitlContact = `{"id":"contact-1","name":"Ada","email":null,"avatar_url":"","joined_at":1577836800,"im_bindings":[{"id":"binding-1","provider":"feishu"}]}`
const hitlRun = `{"id":"run-1","status":"queued","provider":"feishu","channel_id":"channel-1","channel_config_version":9,"started_at":null,"finished_at":null,"error_message":null,"result_counts":{"added":0,"not_matched":0,"failed":0,"removed":0,"skipped":0},"started_by_sys_user_id":"original-admin","initiator_display_name":""}`
const hitlNewCredentials = `{"credentials":{"feishu":{"appId":"app","appSecret":"secret-value"}}}`

type hitlUsers struct {
	biz.UserRepo
	banned bool
	names  map[string]string
}

func (u *hitlUsers) FindUserByID(_ context.Context, id string) (*biz.User, error) {
	name, ok := u.names[id]
	if !ok {
		return nil, eeerrors.ErrorUserNotFound
	}
	status := "active"
	if u.banned {
		status = "banned"
	}
	return &biz.User{ID: id, Name: name, Status: status}, nil
}

type hitlAudit struct{ events []hiauth.AuditEvent }

func (a *hitlAudit) Record(_ context.Context, event hiauth.AuditEvent) error {
	a.events = append(a.events, event)
	return nil
}

func hitlHTTP(t *testing.T, upstreamURL string, users *hitlUsers, audit hiauth.AuditRecorder, logger *slog.Logger) *khttp.Server {
	t.Helper()
	client, err := difyclient.NewForConfig(&difyclient.DifyConfig{Endpoint: upstreamURL, ApiKey: "inner-key", Timeout: time.Second})
	require.NoError(t, err)
	boundary := hiauth.NewMiddleware(users, audit, logger)
	srv := khttp.NewServer(khttp.Middleware(
		obstrace.Middleware(),
		selector.Server(auth.FromCookieOrHeader().WithKey("dashboard-key").WithVerifier(auth.ValidateDynamic).AsMiddleware()).Match(NewWhiteListMatcher()).Build(),
		selector.Server(boundary.Wrap()).Match(hiauth.Matcher).Build(),
	))
	RegisterHumanInputHTTP(srv, service.NewHumanInputService(client, users))
	return srv
}
func hitlRequest(t *testing.T, srv *khttp.Server, method, path, body, actor string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, hitlBase+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if actor != "" {
		token, err := auth.GenerateFinalToken(actor, "session", "dashboard-key", true, time.Hour)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	srv.ServeHTTP(recorder, req)
	return recorder
}
func TestHumanInputRegisteredHTTPContract(t *testing.T) {
	tests := []struct {
		name, method, path, body, upstreamPath, response string
		audited                                          bool
	}{
		{"providers", "GET", "/channel-providers", "", "/channel-providers", `{"im_providers":[{"provider":"feishu","connection_mode":"custom_app"},{"provider":"lark","connection_mode":"custom_app"}]}`, false},
		{"channels", "GET", "/channels", "", "/channels", `{"channels":[` + hitlChannel + `]}`, false},
		{"channel detail", "GET", "/channels/channel-1", "", "/channels/channel-1", `{"summary":` + hitlChannel + `,"credentials":` + hitlConfig + `}`, false},
		{"create", "POST", "/channels", hitlNewCredentials, "/channels", `{"summary":` + hitlChannel + `}`, true},
		{"update", "PATCH", "/channels/channel-1", `{"expectedConfigVersion":"original-version","credentials":{"feishu":{"appSecret":"new-secret"}},"updateMask":"feishu.appSecret"}`, "/channels/channel-1", `{"summary":` + hitlChannel + `}`, true},
		{"delete", "DELETE", "/channels/channel-1?expected_config_version=original-version", "", "/channels/channel-1", `{"channel_id":"channel-1"}`, true},
		{"replace", "POST", "/channels/channel-1:replace", `{"expectedConfigVersion":"original-version","credentials":{"feishu":{"appId":"app","appSecret":"secret-value"}}}`, "/channels/channel-1:replace", `{"summary":` + hitlChannel + `}`, true},
		{"test new", "POST", "/channels:test", hitlNewCredentials, "/channels:test", `{"status":"invalid_credentials","status_description":"The submitted credentials were rejected"}`, false},
		{"test saved", "POST", "/channels/channel-1:test", `{"expectedConfigVersion":"original-version","credentials":{"feishu":{"appSecret":"ignored-secret"}}}`, "/channels/channel-1:test", `{"status":"connected","status_description":""}`, false},
		{"test saved with edits", "POST", "/channels/channel-1:test", `{"expectedConfigVersion":"original-version","credentials":{"feishu":{"appSecret":"new-secret"}},"updateMask":"feishu.appSecret"}`, "/channels/channel-1:test", `{"status":"connected","status_description":""}`, false},
		{"contact detail", "GET", "/contacts/contact-1", "", "/contacts/contact-1", `{"contact":` + hitlContact + `,"im_binding_details":[{"id":"binding-1","provider":"feishu","identity":{"id":"identity-1","provider_user_id":"provider-user","display_name":null,"email":null}}]}`, false},
		{"identities", "GET", "/identities", "", "/identities", `{"data":[{"id":"identity-1","provider":"feishu","provider_user_id":"provider-user","display_name":null,"email":null,"binding_status":"bound"}],"page":1,"limit":20,"total":1}`, false},
		{"set binding", "PUT", "/contacts/contact-1/bindings", `{"identityId":"identity-1"}`, "/contacts/contact-1/bindings", `{"contact":` + hitlContact + `}`, true},
		{"delete binding", "DELETE", "/contacts/contact-1/bindings", "", "/contacts/contact-1/bindings", `{"binding_id":"binding-1"}`, true},
		{"sync create", "POST", "/sync-runs", `{}`, "/sync-runs", `{"run":` + hitlRun + `}`, true},
		{"sync latest", "GET", "/sync-runs/latest", "", "/sync-runs/latest", `{"run":` + hitlRun + `}`, false},
		{"sync records", "GET", "/sync-runs/latest/records?result=IM_SYNC_RESULT_TYPE_NOT_MATCHED", "", "/sync-runs/latest/records", `{"data":[{"id":"record-1","result":{"type":"not_matched","entry":null}}],"page":1,"limit":20,"total":1}`, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				require.Equal(t, "inner-key", r.Header.Get("X-Inner-Api-Key"))
				w.Header().Set("Content-Type", "application/json")
				require.Equal(t, tc.method, r.Method)
				require.Equal(t, hi.BasePath+tc.upstreamPath, r.URL.Path)
				if tc.name == "sync records" {
					require.Equal(t, "not_matched", r.URL.Query().Get("result"))
					require.Equal(t, "20", r.URL.Query().Get("limit"))
				}
				if tc.name == "delete" {
					require.Equal(t, "original-version", r.URL.Query().Get("expected_config_version"))
				}
				if r.Body != nil {
					body, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					switch tc.name {
					case "sync create":
						require.JSONEq(t, `{"started_by_sys_user_id":"current-admin"}`, string(body))
					case "set binding":
						require.JSONEq(t, `{"identity_id":"identity-1"}`, string(body))
					case "test saved":
						require.JSONEq(t, `{"expected_config_version":"original-version","credentials":{"provider":"feishu","app_id":{"type":"unchanged"},"app_secret":{"type":"unchanged"},"verification_token":{"type":"unchanged"},"encrypt_key":{"type":"unchanged"}}}`, string(body))
					case "test saved with edits":
						require.JSONEq(t, `{"expected_config_version":"original-version","credentials":{"provider":"feishu","app_id":{"type":"unchanged"},"app_secret":"new-secret","verification_token":{"type":"unchanged"},"encrypt_key":{"type":"unchanged"}}}`, string(body))
					}
				}
				_, _ = fmt.Fprint(w, tc.response)
			}))
			defer upstream.Close()
			users := &hitlUsers{names: map[string]string{"current-admin": "Current Admin", "original-admin": "Original Admin"}}
			audit := &hitlAudit{}
			srv := hitlHTTP(t, upstream.URL, users, audit, slog.New(slog.DiscardHandler))
			response := hitlRequest(t, srv, tc.method, tc.path, tc.body, "current-admin")
			require.Equal(t, 200, response.Code, response.Body.String())
			require.Equal(t, 1, calls)
			operationID := response.Header().Get("X-Operation-ID")
			require.NotEmpty(t, operationID)
			require.NotEmpty(t, response.Header().Get("X-Correlation-ID"))
			if tc.audited {
				require.Len(t, audit.events, 2)
				require.Equal(t, hiauth.Started, audit.events[0].Outcome)
				require.Equal(t, hiauth.Succeeded, audit.events[1].Outcome)
				require.Equal(t, "current-admin", audit.events[1].ActorID)
				require.Equal(t, operationID, audit.events[1].OperationID)
			} else {
				require.Empty(t, audit.events)
			}
			for _, secret := range []string{"secret-value", "new-secret"} {
				require.NotContains(t, fmt.Sprint(audit.events), secret)
			}
			if strings.HasPrefix(tc.name, "sync ") && tc.name != "sync records" {
				require.Contains(t, response.Body.String(), "Original Admin")
				require.NotContains(t, response.Body.String(), "started_by_sys_user_id")
			}
			if tc.name == "delete binding" {
				require.JSONEq(t, `{}`, response.Body.String())
			}
			var result map[string]any
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
		})
	}
}

func TestHumanInputAuthenticationAndValidation(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; _, _ = fmt.Fprint(w, `{"channels":[]}`) }))
	defer upstream.Close()
	users := &hitlUsers{names: map[string]string{"admin": "Admin"}}
	audit := &hitlAudit{}
	srv := hitlHTTP(t, upstream.URL, users, audit, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, tc := range []struct {
		name, method, path, body, actor string
		status                          int
	}{
		{"anonymous", "GET", "/channels", "", "", 401},
		{"non administrator", "GET", "/channels", "", "dify-account", 401},
		{"negative page", "GET", "/identities?page=-1", "", "admin", 400},
		{"large limit", "GET", "/identities?limit=101", "", "admin", 400},
		{"unknown result", "GET", "/sync-runs/latest/records?result=99", "", "admin", 400},
		{"no result", "GET", "/sync-runs/latest/records", "", "admin", 400},
		{"empty mask", "PATCH", "/channels/channel-1", `{"expectedConfigVersion":"v","credentials":{"slack":{}},"updateMask":""}`, "admin", 400},
		{"wildcard mask", "PATCH", "/channels/channel-1", `{"expectedConfigVersion":"v","credentials":{"slack":{}},"updateMask":"*"}`, "admin", 400},
		{"cross provider mask", "PATCH", "/channels/channel-1", `{"expectedConfigVersion":"v","credentials":{"slack":{}},"updateMask":"feishu.appSecret"}`, "admin", 400},
		{"saved mask without credentials", "POST", "/channels/channel-1:test", `{"expectedConfigVersion":"v","updateMask":"slack.appToken"}`, "admin", 400},
		{"saved missing credentials", "POST", "/channels/channel-1:test", `{"expectedConfigVersion":"v"}`, "admin", 400},
		{"saved null credentials", "POST", "/channels/channel-1:test", `{"expectedConfigVersion":"v","credentials":null}`, "admin", 400},
		{"saved null provider", "POST", "/channels/channel-1:test", `{"expectedConfigVersion":"v","credentials":{"slack":null}}`, "admin", 400},
		{"saved empty mask", "POST", "/channels/channel-1:test", `{"expectedConfigVersion":"v","credentials":{"slack":{}},"updateMask":""}`, "admin", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := hitlRequest(t, srv, tc.method, tc.path, tc.body, tc.actor)
			require.Equal(t, tc.status, response.Code, response.Body.String())
			require.NotContains(t, response.Body.String(), "secret-value")
		})
	}
	users.banned = true
	require.Equal(t, 401, hitlRequest(t, srv, "GET", "/channels", "", "admin").Code)
	require.Zero(t, calls)
}

func TestHumanInputErrorMappingAndAuditOutcomes(t *testing.T) {
	for _, tc := range []struct {
		code         string
		status, want int
		reason       string
	}{
		{"not_found", 404, 404, "HUMAN_INPUT_CHANNEL_NOT_FOUND"},
		{"conflict", 409, 409, "HUMAN_INPUT_CHANNEL_ALREADY_CONFIGURED"},
		{"im_integration_not_configured", 404, 404, "HUMAN_INPUT_CHANNEL_NOT_CONFIGURED"},
		{"provider_configuration_updated", 409, 409, "HUMAN_INPUT_PROVIDER_CONFIGURATION_UPDATED"},
		{"replacement_required", 409, 409, "HUMAN_INPUT_REPLACEMENT_REQUIRED"},
		{"contact_not_found", 404, 404, "HUMAN_INPUT_CONTACT_NOT_FOUND"},
		{"im_identity_not_found", 404, 404, "HUMAN_INPUT_IM_IDENTITY_NOT_FOUND"},
		{"im_binding_not_found", 404, 404, "HUMAN_INPUT_IM_BINDING_NOT_FOUND"},
		{"im_binding_conflict", 409, 409, "HUMAN_INPUT_IM_BINDING_CONFLICT"},
		{"im_sync_run_not_found", 404, 404, "HUMAN_INPUT_IM_SYNC_RUN_NOT_FOUND"},
		{"im_sync_revision_changed", 409, 409, "HUMAN_INPUT_IM_SYNC_REVISION_CHANGED"},
		{"im_sync_dispatch_unavailable", 503, 503, "HUMAN_INPUT_IM_SYNC_DISPATCH_UNAVAILABLE"},
		{"bad_request", 400, 400, "INVALID_ARGUMENT"},
		{"invalid_param", 400, 400, "INVALID_ARGUMENT"},
		{"credential_unavailable", 503, 502, "INTERNAL"},
		{"not_found", 500, 500, "HUMAN_INPUT_CHANNEL_NOT_FOUND"},
		{"im_binding_conflict", 400, 400, "HUMAN_INPUT_IM_BINDING_CONFLICT"},
		{"im_sync_dispatch_unavailable", 409, 409, "HUMAN_INPUT_IM_SYNC_DISPATCH_UNAVAILABLE"},
		{"bad_request", 500, 400, "INVALID_ARGUMENT"},
		{"invalid_param", 500, 400, "INVALID_ARGUMENT"},
		{"", 404, 502, "INTERNAL"},
		{"unknown_upstream_code", 401, 502, "INTERNAL"},
	} {
		t.Run(fmt.Sprintf("%s/%d", tc.code, tc.status), func(t *testing.T) {
			calls := 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(tc.status)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": tc.code, "message": "secret-value"})
			}))
			defer upstream.Close()
			audit := &hitlAudit{}
			users := &hitlUsers{names: map[string]string{"admin": "Admin"}}
			srv := hitlHTTP(t, upstream.URL, users, audit, slog.New(slog.NewTextHandler(io.Discard, nil)))
			response := hitlRequest(t, srv, "POST", "/channels", hitlNewCredentials, "admin")
			require.Equal(t, tc.want, response.Code, response.Body.String())
			require.Contains(t, response.Body.String(), tc.reason)
			require.NotContains(t, response.Body.String(), "secret-value")
			require.Equal(t, 1, calls)
			require.Len(t, audit.events, 2)
			want := hiauth.Rejected
			if tc.want >= 500 {
				want = hiauth.Unknown
			}
			require.Equal(t, want, audit.events[1].Outcome)
		})
	}
}

func TestHumanInputDashboardAuthSelectors(t *testing.T) {
	srv := khttp.NewServer()
	RegisterHumanInputHTTP(srv, &service.HumanInputService{})
	count := 0
	require.NoError(t, srv.WalkRoute(func(info khttp.RouteInfo) error {
		count++
		require.True(t, strings.HasPrefix(info.Path, hitlBase))
		return nil
	}))
	require.Equal(t, 16, count)
	for _, operation := range []string{v1.OperationEnterpriseIMChannelCreateIMChannel, v1.OperationEnterpriseContactGetContact, v1.OperationEnterpriseIMSyncCreateIMSyncRun} {
		require.True(t, NewWhiteListMatcher()(context.Background(), operation))
		require.False(t, NewInnerRouterList()(context.Background(), operation))
		require.False(t, NewDifyUserRouterList()(context.Background(), operation))
		require.True(t, NewMFACompletedAuthRouterList()(context.Background(), operation))
		require.True(t, NewLicenseRouterList()(context.Background(), operation))
		require.True(t, NewOverLimitRouterList()(context.Background(), operation))
	}
}

func TestHumanInputTimeoutAuditAndRefresh(t *testing.T) {
	var commands atomic.Int32
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			commands.Add(1)
			<-release
			return
		}
		_, _ = fmt.Fprint(w, `{"channels":[]}`)
	}))
	defer upstream.Close()
	defer close(release)
	audit := &hitlAudit{}
	users := &hitlUsers{names: map[string]string{"admin": "Admin"}}
	srv := hitlHTTP(t, upstream.URL, users, audit, slog.New(slog.NewTextHandler(io.Discard, nil)))
	response := hitlRequest(t, srv, "POST", "/channels", hitlNewCredentials, "admin")
	require.Equal(t, 502, response.Code, response.Body.String())
	require.Equal(t, int32(1), commands.Load())
	require.Len(t, audit.events, 2)
	require.Equal(t, hiauth.Unknown, audit.events[1].Outcome)
	require.Equal(t, 200, hitlRequest(t, srv, "GET", "/channels", "", "admin").Code)
	require.Equal(t, int32(1), commands.Load())
	require.Len(t, audit.events, 2)
}
func TestHumanInputTracingExcludesPayloads(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	defer otel.SetTracerProvider(previous)
	defer provider.Shutdown(context.Background())
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(400)
			_, _ = fmt.Fprint(w, `{"code":"bad_request","message":"secret-value"}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"data":[],"page":1,"limit":20,"total":0}`)
	}))
	defer upstream.Close()
	srv := hitlHTTP(t, upstream.URL, &hitlUsers{names: map[string]string{"admin": "Admin"}}, hiauth.NoopAuditRecorder{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	require.Equal(t, 400, hitlRequest(t, srv, "POST", "/channels", hitlNewCredentials, "admin").Code)
	require.Equal(t, 200, hitlRequest(t, srv, "GET", "/identities?keyword=private-email@example.com", "", "admin").Code)
	spans := exporter.GetSpans()
	require.Len(t, spans, 2)
	data, err := json.Marshal(spans)
	require.NoError(t, err)
	require.NotContains(t, string(data), "secret-value")
	require.NotContains(t, string(data), "private-email@example.com")
}
