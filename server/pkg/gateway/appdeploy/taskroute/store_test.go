package taskroute

import (
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
)

func testRoute() Route {
	return Route{
		TaskID:           "11111111-1111-1111-1111-111111111111",
		Target:           apprunnerroute.RouteTarget{Kind: apprunnerroute.TargetKindDirect, DirectUpstream: "runner.internal:5001"},
		TenantID:         "tenant-1",
		AppID:            "app-1",
		EnvironmentID:    "environment-1",
		DeploymentID:     "deployment-1",
		RevisionID:       "revision-1",
		Generation:       7,
		InvokeFrom:       runtimeidentity.InvokeFromServiceAPI,
		CredentialDigest: "credential-digest",
	}
}

func TestStore_RoundTripsRouteAcrossGatewayClients(t *testing.T) {
	t.Parallel()

	mini := miniredis.RunT(t)
	writerClient := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	readerClient := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { require.NoError(t, writerClient.Close()) })
	t.Cleanup(func() { require.NoError(t, readerClient.Close()) })
	writer := NewStore(writerClient)
	reader := NewStore(readerClient)
	route := testRoute()

	require.NoError(t, writer.Save(t.Context(), route))
	got, err := reader.Load(t.Context(), route.TaskID)
	require.NoError(t, err)
	require.Equal(t, route, got)
	require.Equal(t, taskRouteCrashCleanupRetention, mini.TTL(keyPrefix+route.TaskID))
}

func TestStore_RejectsDuplicateTaskID(t *testing.T) {
	t.Parallel()

	mini := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	store := NewStore(client)
	route := testRoute()

	require.NoError(t, store.Save(t.Context(), route))
	require.EqualError(t, store.Save(t.Context(), route), "taskroute: task id already exists")
}

func TestStore_RejectsInvalidStoredRoute(t *testing.T) {
	t.Parallel()

	mini := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	store := NewStore(client)
	taskID := testRoute().TaskID

	for name, payload := range map[string]string{
		"malformed json":     `{`,
		"mismatched task id": `{"task_id":"22222222-2222-2222-2222-222222222222"}`,
		"invalid target":     `{"task_id":"11111111-1111-1111-1111-111111111111","tenant_id":"tenant-1","app_id":"app-1","environment_id":"environment-1","deployment_id":"deployment-1","revision_id":"revision-1","generation":1,"invoke_from":"service-api","credential_digest":"digest","target":{"kind":"direct","direct_upstream":"http://runner.internal:5001"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, client.Set(t.Context(), keyPrefix+taskID, payload, taskRouteCrashCleanupRetention).Err())
			_, err := store.Load(t.Context(), taskID)
			require.Error(t, err)
		})
	}
}

func TestStore_DeleteRemovesRoute(t *testing.T) {
	t.Parallel()

	mini := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	store := NewStore(client)
	route := testRoute()

	require.NoError(t, store.Save(t.Context(), route))
	require.NoError(t, store.Delete(t.Context(), route.TaskID))
	_, err := store.Load(t.Context(), route.TaskID)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestStore_ReturnsNotFoundForUnknownTask(t *testing.T) {
	t.Parallel()

	mini := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })

	store := NewStore(client)
	_, err := store.Load(t.Context(), "11111111-1111-1111-1111-111111111111")
	require.ErrorIs(t, err, ErrNotFound)
}
