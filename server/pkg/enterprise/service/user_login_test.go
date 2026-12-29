package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	berror "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

type noUsersRepo struct {
	biz.UserRepo
}

func (noUsersRepo) FindUserByEmail(context.Context, string) (*biz.User, error) {
	return nil, berror.ErrorUserEmailNotFound
}

func newLoginTestHandler(t *testing.T, limit int32) http.Handler {
	t.Helper()
	client := goredis.NewClient(&goredis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { _ = client.Close() })
	c := &conf.Server{
		Dify:       &conf.Server_Dify{},
		Enterprise: &conf.Server_Enterprise{FailedEmailPasswordLoginRateLimit: limit},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	sysConfig := biz.NewSysConfigUsecase(&fakeSysConfigRepo{values: map[string]string{
		sysconf.SYSTEM_USER_SETTING.Key(): `{"enable_email_password_login":true}`,
	}}, c, logger)
	uc := biz.NewUserUsecase(noUsersRepo{}, sysConfig, logger, c, redisutil.NewDifyRedis(client), nil)
	return NewUserService(uc, nil, nil, nil, sysConfig, nil).Login()
}

func postLogin(handler http.Handler, body string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/v1/dashboard/api/login", strings.NewReader(body))
	for name, value := range headers {
		r.Header.Set(name, value)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func TestLoginHandler_CountsPasswordsThatAreNotBase64(t *testing.T) {
	const limit = 6
	handler := newLoginTestHandler(t, limit)

	for i := range 15 {
		want := berror.ErrorEmailOrPasswordIncorrect
		if i >= limit {
			want = berror.ErrorSysUserRateLimitExceeded
		}
		w := postLogin(handler, fmt.Sprintf(`{"email":"admin@example.com","password":"%d"}`, 10+i), nil)
		var got struct {
			Reason string `json:"reason"`
		}
		if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
			t.Fatalf("attempt %d: decode response: %v", i+1, err)
		}
		if w.Code != int(want.Code) || got.Reason != want.Reason {
			t.Fatalf("attempt %d: got %d %s, want %d %s", i+1, w.Code, got.Reason, want.Code, want.Reason)
		}
	}
}

func TestLoginHandler_RejectsOversizedBody(t *testing.T) {
	handler := newLoginTestHandler(t, 6)
	w := postLogin(handler, fmt.Sprintf(`{"email":"%s","password":"x"}`, strings.Repeat("a", maxLoginBodyBytes)), nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestLoginHandler_ClientIPHeaders(t *testing.T) {
	const limit = 3
	const gatewayIP = "10.0.0.1"
	tests := []struct {
		name        string
		headers     func(attempt int) map[string]string
		wantLimited bool
	}{
		{"forged CF-Connecting-IP", func(i int) map[string]string {
			return map[string]string{"X-Forwarded-For": gatewayIP, "CF-Connecting-IP": fmt.Sprintf("6.6.6.%d", i)}
		}, true},
		{"forged CF-Connecting-IP without X-Forwarded-For", func(i int) map[string]string {
			return map[string]string{"CF-Connecting-IP": fmt.Sprintf("6.6.6.%d", i)}
		}, true},
		{"forged X-Real-IP", func(i int) map[string]string {
			return map[string]string{"X-Forwarded-For": gatewayIP, "X-Real-IP": fmt.Sprintf("6.6.6.%d", i)}
		}, true},
		{"no headers", func(int) map[string]string { return nil }, true},
		{"empty X-Forwarded-For entry", func(int) map[string]string {
			return map[string]string{"X-Forwarded-For": " , "}
		}, true},
		{"different X-Forwarded-For", func(i int) map[string]string {
			return map[string]string{"X-Forwarded-For": fmt.Sprintf("10.0.0.%d", i)}
		}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := newLoginTestHandler(t, limit)
			var last *httptest.ResponseRecorder
			for i := range limit + 1 {
				last = postLogin(handler, `{"email":"admin@example.com","password":"d3Jvbmc="}`, tt.headers(i))
			}
			limited := strings.Contains(last.Body.String(), berror.ErrorSysUserRateLimitExceeded.Reason)
			if limited != tt.wantLimited {
				t.Fatalf("limited = %v, want %v; body: %s", limited, tt.wantLimited, last.Body)
			}
		})
	}
}
