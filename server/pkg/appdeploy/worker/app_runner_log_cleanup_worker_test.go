package worker

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/durationpb"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
)

func newAppRunnerLogCleanupWorker(
	t *testing.T,
	leases *workerLeaseProvider,
) (*AppRunnerLogCleanupWorker, *workerTestRepos) {
	t.Helper()
	repos := mustNewWorkerTestRepos()
	t.Cleanup(func() {
		require.NoError(t, repos.close())
	})
	retention, err := biz.NewAppRunnerLogRetention(30)
	require.NoError(t, err)
	usecase := biz.NewAppRunnerLogRetentionUsecase(
		appdeploydata.NewAppRunnerLogRetentionRepo(repos.enterprise),
		retention,
	)
	worker, err := NewAppRunnerLogCleanupWorker(
		usecase,
		leases,
		&conf.Server{AppRunnerLog: &conf.Server_AppRunnerLog{
			CleanupCron:    "0 0 * * *",
			CleanupTimeout: durationpb.New(time.Minute),
		}},
		slog.New(slog.DiscardHandler),
	)
	require.NoError(t, err)
	return worker, repos
}

func TestAppRunnerLogCleanupWorker_DeletesExpiredRowsAndReleasesLease(t *testing.T) {
	lease := &workerLease{}
	worker, repos := newAppRunnerLogCleanupWorker(
		t,
		&workerLeaseProvider{lease: lease, acquired: true},
	)
	client := (*ent.Client)(repos.enterprise)
	runAt := time.Date(2026, 8, 20, 15, 4, 5, 0, time.UTC)
	_, err := client.AppRunnerLog.Create().
		SetTimestamp(runAt).
		SetAppID(uuid.New()).
		SetCreatedAt(runAt.AddDate(0, 0, -30).Add(-time.Microsecond)).
		Save(t.Context())
	require.NoError(t, err)
	retained, err := client.AppRunnerLog.Create().
		SetTimestamp(runAt.AddDate(0, 0, -90)).
		SetAppID(uuid.New()).
		SetCreatedAt(runAt.AddDate(0, 0, -30)).
		Save(t.Context())
	require.NoError(t, err)

	worker.runTick(t.Context(), runAt)

	rows, err := client.AppRunnerLog.Query().All(t.Context())
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, retained.ID, rows[0].ID)
	require.Equal(t, int32(1), lease.releases.Load())
	require.False(t, lease.releaseCtxCancelled.Load())
}

func TestAppRunnerLogCleanupWorker_ContentionLeavesRowsUntouched(t *testing.T) {
	lease := &workerLease{}
	worker, repos := newAppRunnerLogCleanupWorker(
		t,
		&workerLeaseProvider{lease: lease, acquired: false},
	)
	client := (*ent.Client)(repos.enterprise)
	runAt := time.Date(2026, 8, 20, 15, 4, 5, 0, time.UTC)
	_, err := client.AppRunnerLog.Create().
		SetAppID(uuid.New()).
		SetCreatedAt(runAt.AddDate(0, 0, -31)).
		Save(t.Context())
	require.NoError(t, err)

	worker.runTick(t.Context(), runAt)

	count, err := client.AppRunnerLog.Query().Count(t.Context())
	require.NoError(t, err)
	require.Equal(t, 1, count)
	require.Zero(t, lease.releases.Load())
}

func TestAppRunnerLogCleanupWorker_TimeoutEndsTheTickAndReleasesLease(t *testing.T) {
	lease := &workerLease{}
	worker, _ := newAppRunnerLogCleanupWorker(
		t,
		&workerLeaseProvider{lease: lease, acquired: true},
	)
	worker.timeout = 5 * time.Millisecond
	worker.cleanup = func(ctx context.Context, _ time.Time) (int, error) {
		<-ctx.Done()
		return 0, ctx.Err()
	}

	worker.runTick(t.Context(), time.Now())

	require.Equal(t, int32(1), lease.releases.Load())
	require.False(t, lease.releaseCtxCancelled.Load())
}
