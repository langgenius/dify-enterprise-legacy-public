package humaninput

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/auth/jwtctx"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/stretchr/testify/require"
)

type testUsers struct{ biz.UserRepo }

func (testUsers) FindUserByID(context.Context, string) (*biz.User, error) {
	return &biz.User{ID: "admin", Status: "active"}, nil
}

type testRecorder struct {
	events []AuditEvent
	fail   bool
}

func (r *testRecorder) Record(_ context.Context, event AuditEvent) error {
	r.events = append(r.events, event)
	if r.fail {
		return errors.New("secret-value")
	}
	return nil
}
func TestHumanInputAuditUnknownAndRecorderFailure(t *testing.T) {
	recorder := &testRecorder{fail: true}
	var logs strings.Builder
	boundary := NewMiddleware(testUsers{}, recorder, slog.New(slog.NewTextHandler(&logs, nil)))
	ctx := jwtctx.NewContext(context.Background(), &auth.EnterpriseClaims{UserID: "admin"})
	calls := 0
	handler := boundary.Wrap()(func(ctx context.Context, req any) (any, error) {
		calls++
		require.Equal(t, "admin", ActorID(ctx))
		panic("secret-value")
	})
	_, err := handler(ctx, &v1.CreateIMChannelRequest{})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "secret-value")
	require.Equal(t, 1, calls)
	require.Len(t, recorder.events, 2)
	require.Equal(t, Unknown, recorder.events[1].Outcome)
	require.NotContains(t, logs.String(), "secret-value")
}
func TestHumanInputAuditNoopAndPrincipalType(t *testing.T) {
	boundary := NewMiddleware(testUsers{}, NewNoopAuditRecorder(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	calls := 0
	handler := boundary.Wrap()(func(context.Context, any) (any, error) { calls++; return &v1.IMChannel{Id: "channel"}, nil })
	_, err := handler(jwtctx.NewContext(context.Background(), &auth.DifyClaims{UserID: "admin"}), &v1.CreateIMChannelRequest{})
	require.Error(t, err)
	require.Zero(t, calls)
	_, err = handler(jwtctx.NewContext(context.Background(), &auth.EnterpriseClaims{UserID: "admin"}), &v1.CreateIMChannelRequest{})
	require.NoError(t, err)
	require.Equal(t, 1, calls)
}
