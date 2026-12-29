package apprunnerroute

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestRouteHelpers(t *testing.T) {
	envID := uuid.MustParse("12345678-aaaa-bbbb-cccc-111111111111")
	require.Equal(t, "apprunner-12345678aaaabbbbcccc111111111111", BuildAppRunnerServiceName(envID))
	require.Equal(t, "apitoken:route:abc123", RouteCacheKey("abc123"))
}

func TestRouteDigest(t *testing.T) {
	// Deterministic, secret-sensitive, token-sensitive, and never leaking the
	// plaintext. The golden value pins the HMAC-SHA256 algorithm so a change to
	// either the enterprise or gateway caller that reimplements it drifts loudly.
	require.Equal(t,
		"7ef9ced002f323c8d97d10219a08c6a9bc82f3720ca294583114c89d04696e2a",
		RouteDigest("secret", "app-token"),
	)
	require.Equal(t, RouteDigest("secret", "app-token"), RouteDigest("secret", "app-token"))
	require.NotEqual(t, RouteDigest("secret", "app-token"), RouteDigest("other", "app-token"))
	require.NotEqual(t, RouteDigest("secret", "app-token"), RouteDigest("secret", "app-token2"))
	require.NotContains(t, RouteDigest("secret", "app-token"), "app-token")
}

func TestCachedRouteTargetUpstream(t *testing.T) {
	upstream, err := (CachedRoute{TargetKind: TargetKindK8sService, ServiceName: "runner", Namespace: "ns", ServicePort: 5001}).TargetUpstream()
	require.NoError(t, err)
	require.Equal(t, "runner.ns.svc.cluster.local:5001", upstream)

	upstream, err = (CachedRoute{TargetKind: TargetKindDirect, DirectUpstream: "host.docker.internal:18080"}).TargetUpstream()
	require.NoError(t, err)
	require.Equal(t, "host.docker.internal:18080", upstream)

	for _, route := range []CachedRoute{
		{},
		{TargetKind: TargetKindK8sService, ServiceName: "runner", Namespace: "ns"},
		{TargetKind: TargetKindDirect, DirectUpstream: "http://127.0.0.1:18080"},
		{TargetKind: TargetKindDirect, DirectUpstream: "127.0.0.1"},
		{TargetKind: TargetKindDirect, DirectUpstream: "127.0.0.1:99999"},
	} {
		_, err := route.TargetUpstream()
		require.ErrorIs(t, err, ErrInvalidRouteTarget)
	}
}
