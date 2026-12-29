package runtimeproxy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
)

func TestForwardCleansUpTaskRoutesAfterUpstreamReturns(t *testing.T) {
	upstreamErr := errors.New("upstream failed")
	for _, test := range []struct {
		name        string
		startsTask  bool
		upstreamErr error
	}{
		{name: "non-task success"},
		{name: "non-task error", upstreamErr: upstreamErr},
		{name: "task success", startsTask: true},
		{name: "task error", startsTask: true, upstreamErr: upstreamErr},
	} {
		t.Run(test.name, func(t *testing.T) {
			mini := miniredis.RunT(t)
			client := redis.NewClient(&redis.Options{Addr: mini.Addr()})
			t.Cleanup(func() { _ = client.Close() })
			proxy, err := New("test-inner-secret", client)
			require.NoError(t, err)
			request := Request{
				Route: &apprunnerroute.CachedRoute{
					TargetKind:           apprunnerroute.TargetKindDirect,
					DirectUpstream:       "app-runner:8080",
					TenantID:             uuid.NewString(),
					AppID:                uuid.NewString(),
					EnvironmentID:        uuid.NewString(),
					DeploymentID:         uuid.NewString(),
					ServingRevisionID:    uuid.NewString(),
					AssignmentGeneration: 1,
				},
				InvokeFrom:       runtimeidentity.InvokeFromServiceAPI,
				CredentialDigest: "credential-digest",
				StartsTask:       test.startsTask,
			}
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			ctx = context.WithValue(ctx, caddyhttp.VarsCtxKey, map[string]any{})
			r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/workflows/run", nil)
			calls := 0
			var upstream any
			var identityToken string
			var taskRoutesDuringRequest int
			next := caddyhttp.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) error {
				calls++
				upstream = caddyhttp.GetVar(r.Context(), UpstreamVar)
				identityToken = r.Header.Get(runtimeidentity.Header)
				taskRoutesDuringRequest = len(mini.Keys())
				cancel()
				return test.upstreamErr
			})

			err = proxy.Forward(httptest.NewRecorder(), r, next, request)

			require.ErrorIs(t, err, test.upstreamErr)
			require.Equal(t, 1, calls)
			require.Equal(t, "app-runner:8080", upstream)
			require.NotEmpty(t, identityToken)
			if test.startsTask {
				require.Equal(t, 1, taskRoutesDuringRequest, "the task route must survive until upstream returns")
			}
			require.Empty(t, mini.Keys())
			if !test.startsTask {
				require.Zero(t, mini.CommandCount(), "non-task requests do not access Redis")
			}
		})
	}
}
