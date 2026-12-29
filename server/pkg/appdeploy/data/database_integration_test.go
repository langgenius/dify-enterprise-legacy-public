//go:build integration

package data

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterpriseent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
)

type integrationDataSource struct {
	driver common.DBDriver
	source string
}

func (d integrationDataSource) GetDriver() common.DBDriver { return d.driver }
func (d integrationDataSource) GetSource() (string, error) { return d.source, nil }

func TestDatabaseCompatibility(t *testing.T) {
	driver := common.DBDriver(os.Getenv("APPDEPLOY_TEST_DB_ENGINE"))
	require.Contains(t, []common.DBDriver{common.EnginePostgres, common.EngineMySQL, common.EngineTiDB}, driver)
	source := strings.TrimSpace(os.Getenv("APPDEPLOY_TEST_DB_DSN"))
	require.NotEmpty(t, source)

	client, err := basedata.NewEnterpriseClientWithMigrateForTest(integrationDataSource{driver: driver, source: source})
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterpriseent.Client)(client).Close() })

	now := time.Now().UTC()
	environment := &biz.Environment{
		ID:                 uuid.New(),
		Name:               "appdeploy-" + uuid.NewString(),
		Mode:               appdeploy.EnvironmentModeIsolated,
		Backend:            appdeploy.EnvironmentBackendKubernetes,
		Namespace:          "appdeploy-" + uuid.NewString(),
		CPUPool:            milliCPU(2.5),
		Status:             appdeploy.EnvironmentStatusReady,
		AssignmentRevision: 1,
		Version:            1,
		CreatedBy:          uuid.New(),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	environments := NewEnvironmentRepo(client)
	require.NoError(t, createEnvironmentInTx(t.Context(), environments, environment, seedCPUQuota))
	storedEnvironment, err := environments.Get(t.Context(), environment.ID)
	require.NoError(t, err)
	require.Equal(t, environment.CPUPool, storedEnvironment.CPUPool)

	deployment := biz.NewDeployment(biz.DeploymentRef{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: environment.ID,
	}, now)
	deployments := NewDeploymentRepo(client, nil)
	require.NoError(t, basedata.WithTx(t.Context(), deployments, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		return txDeployments.Create(ctx, deployment)
	}))
	storedDeployment, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.Equal(t, deployment.IsolatedCPU, storedDeployment.IsolatedCPU)

	artifact := &appdeploy.Artifact{
		Kind: appdeploy.KindWorkflow,
		DSL:  []byte("app:\n  name: database compatibility\n"),
	}
	artifact.DSLHash = artifact.ComputeDSLHash()
	artifact.Digest = artifact.ComputeDigest()
	artifactID, err := createArtifactInTx(t.Context(), NewArtifactRepo(client), deployment.TenantID, deployment.AppID, artifact)
	require.NoError(t, err)

	sourceVersionID := uuid.New()
	revision := &biz.DeploymentRevision{
		ID:           uuid.New(),
		DeploymentID: deployment.ID,
		OperationID:  uuid.New(),
		Status:       appdeploy.RevisionStatusPreparing,
		Target: &biz.DeploymentTarget{
			ArtifactID:      artifactID,
			SourceVersionID: sourceVersionID,
			Kind:            appdeploy.KindWorkflow,
		},
		CreatedAt: now,
	}
	envs := []*biz.RevisionEnvValue{
		{
			ID:             uuid.New(),
			RevisionID:     revision.ID,
			Key:            "FOO",
			ValueType:      appdeploy.EnvVarValueTypeString,
			ValueSource:    appdeploy.EnvVarValueSourceCustom,
			PlaintextValue: strings.Repeat("v", 512),
			CreatedAt:      now,
		},
		{
			ID:             uuid.New(),
			RevisionID:     revision.ID,
			Key:            "foo",
			ValueType:      appdeploy.EnvVarValueTypeSecret,
			ValueSource:    appdeploy.EnvVarValueSourceCustom,
			EncryptedValue: []byte(strings.Repeat("e", 70*1024)),
			CreatedAt:      now,
		},
	}
	require.NoError(t, basedata.WithTx(t.Context(), NewDeploymentRevisionRepo(client), func(ctx context.Context, txRevisions biz.DeploymentRevisionTxRepo) error {
		return txRevisions.Create(ctx, revision, envs, nil)
	}))
	verifyAppRunnerLogNameSearch(t, client, deployment, environment.ID)

	runner, err := getOrCreateRunnerInTx(t.Context(), NewRunnerRepo(client), biz.CreateRunnerCmd{
		ID:            uuid.New(),
		OwnerType:     biz.RunnerOwnerTypeDeployment,
		OwnerID:       deployment.ID,
		EnvironmentID: environment.ID,
	})
	require.NoError(t, err)
	require.Equal(t, deployment.ID, runner.OwnerID)

	verifyConcurrentCPUQuota(t, NewEnvironmentRepo(client))
	verifyConcurrentPoolAdmission(t, client)
}

func verifyAppRunnerLogNameSearch(
	t *testing.T,
	client basedata.EnterpriseClient,
	deployment *biz.Deployment,
	environmentID uuid.UUID,
) {
	t.Helper()
	now := time.Now().UTC()
	appName := "database-compatibility-" + uuid.NewString()
	seedDeploymentOperationApp(
		t,
		NewDeploymentOperationRepo(client),
		deployment.TenantID,
		deployment.AppID,
		environmentID,
		appName,
		now,
	)
	row, err := (*enterpriseent.Client)(client).AppRunnerLog.Create().
		SetTimestamp(now).
		SetAppID(deployment.AppID).
		SetTenantID(deployment.TenantID.String()).
		SetEnvironmentID(environmentID.String()).
		SetInvokeFrom("web-app").
		Save(t.Context())
	require.NoError(t, err)

	selector := biz.AppRunnerLogSelector{
		Since:           now.Add(-time.Minute),
		Until:           now.Add(time.Minute),
		AppNameContains: appName,
	}
	repo := NewAppRunnerLogRepo(client)
	rows, err := repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector: selector,
		Limit:    10,
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{row.ID}, appRunnerLogIDs(rows))
	count, err := repo.Count(t.Context(), selector)
	require.NoError(t, err)
	require.Equal(t, int64(1), count)
	latest, err := repo.LatestByEnvironment(t.Context(), selector)
	require.NoError(t, err)
	require.Len(t, latest, 1)
	require.WithinDuration(t, row.Timestamp, latest[environmentID.String()], time.Millisecond)
}

func TestPostgresTransactionSemantics(t *testing.T) {
	source := strings.TrimSpace(os.Getenv("APPDEPLOY_TEST_DB_DSN"))
	if source == "" {
		t.Skip("APPDEPLOY_TEST_DB_DSN is not configured")
	}
	driver := common.DBDriver(os.Getenv("APPDEPLOY_TEST_DB_ENGINE"))
	if driver != common.EnginePostgres {
		t.Skipf("requires %s, got %q", common.EnginePostgres, driver)
	}
	dataSource := integrationDataSource{driver: driver, source: source}

	client, err := basedata.NewEnterpriseClientWithMigrateForTest(dataSource)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterpriseent.Client)(client).Close() })
	contender, err := basedata.NewEnterpriseClient(dataSource)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterpriseent.Client)(contender).Close() })
	observer, err := basedata.NewEnterpriseClient(dataSource)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterpriseent.Client)(observer).Close() })

	t.Run("GetForUpdate blocks a competing update", func(t *testing.T) {
		deployment := createIntegrationDeployment(t, client)
		lockedRepo, transaction := beginIntegrationDeploymentTransaction(t, NewDeploymentRepo(client, nil))
		_, err := lockedRepo.GetForUpdate(t.Context(), deployment.ID)
		require.NoError(t, err)

		updateContext, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()
		err = (*enterpriseent.Client)(contender).Deployment.UpdateOneID(deployment.ID).
			SetGeneration(1).
			Exec(updateContext)
		require.Error(t, err)
		require.ErrorIs(t, updateContext.Err(), context.DeadlineExceeded)

		require.NoError(t, transaction.Rollback())
		require.NoError(t, (*enterpriseent.Client)(contender).Deployment.UpdateOneID(deployment.ID).
			SetGeneration(1).
			Exec(t.Context()))
	})

	t.Run("Get allows a competing update", func(t *testing.T) {
		deployment := createIntegrationDeployment(t, client)
		_, err := NewDeploymentRepo(client, nil).Get(t.Context(), deployment.ID)
		require.NoError(t, err)

		updateContext, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		require.NoError(t, (*enterpriseent.Client)(contender).Deployment.UpdateOneID(deployment.ID).
			SetGeneration(1).
			Exec(updateContext))
	})

	t.Run("environment patch validates the locked state", func(t *testing.T) {
		initialMemoryMiB := int64(600)
		now := time.Now().UTC()
		environment := &biz.Environment{
			ID:                 uuid.New(),
			Name:               "environment-lock-" + uuid.NewString(),
			Mode:               appdeploy.EnvironmentModeShared,
			Backend:            appdeploy.EnvironmentBackendKubernetes,
			Namespace:          "environment-lock-" + uuid.NewString(),
			CPUPool:            milliCPU(1),
			Status:             appdeploy.EnvironmentStatusReady,
			AssignmentRevision: 1,
			Version:            1,
			CreatedBy:          uuid.New(),
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		require.NoError(t, createEnvironmentInTx(
			t.Context(), NewEnvironmentRepo(client), environment, seedCPUQuota,
		))

		lockedRepo, transaction := beginIntegrationEnvironmentTransaction(t, NewEnvironmentRepo(client))
		increasedCPU := milliCPU(4)
		_, err := lockedRepo.UpdateWithinAppRunnerCPUQuota(t.Context(), biz.UpdateEnvironmentCmd{
			ID:      environment.ID,
			CPUPool: &increasedCPU,
		}, seedCPUQuota)
		require.NoError(t, err)

		backend := make(chan postgresBackend, 1)
		result := make(chan error, 1)
		go func() {
			result <- updateEnvironmentWithBackend(t.Context(), NewEnvironmentRepo(contender), backend, biz.UpdateEnvironmentCmd{
				ID:           environment.ID,
				MaxMemoryMiB: &initialMemoryMiB,
			})
		}()
		contenderBackend := <-backend
		require.NoError(t, contenderBackend.err)
		waitContext, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		require.NoError(t, waitForPostgresLock(waitContext, observer, contenderBackend.pid))

		require.NoError(t, transaction.Commit())
		select {
		case err := <-result:
			require.ErrorIs(t, err, biz.ErrInvalidArgument)
		case <-time.After(5 * time.Second):
			require.Fail(t, "competing update did not resume after the lock was released")
		}

		stored, err := NewEnvironmentRepo(client).Get(t.Context(), environment.ID)
		require.NoError(t, err)
		require.Equal(t, increasedCPU, stored.CPUPool)
		require.Nil(t, stored.MaxMemoryMiB)
	})
}

func createIntegrationDeployment(t *testing.T, client basedata.EnterpriseClient) *biz.Deployment {
	t.Helper()
	deployment := biz.NewDeployment(biz.DeploymentRef{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: uuid.New(),
	}, time.Now())
	require.NoError(t, basedata.WithTx(t.Context(), NewDeploymentRepo(client, nil), func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		return txDeployments.Create(ctx, deployment)
	}))
	return deployment
}

func beginIntegrationDeploymentTransaction(
	t *testing.T,
	repo biz.DeploymentRepo,
) (biz.DeploymentTxRepo, basedata.Transaction) {
	t.Helper()
	transactional, err := repo.Begin(t.Context())
	require.NoError(t, err)
	transaction := transactional.GetTx()
	require.NotNil(t, transaction)
	t.Cleanup(func() { _ = transaction.Rollback() })
	return transactional.Unwrap(), transaction
}

func beginIntegrationEnvironmentTransaction(
	t *testing.T,
	repo biz.EnvironmentRepo,
) (biz.EnvironmentTxRepo, basedata.Transaction) {
	t.Helper()
	transactional, err := repo.Begin(t.Context())
	require.NoError(t, err)
	transaction := transactional.GetTx()
	require.NotNil(t, transaction)
	t.Cleanup(func() { _ = transaction.Rollback() })
	return transactional.Unwrap(), transaction
}

type postgresBackend struct {
	pid int
	err error
}

func updateEnvironmentWithBackend(
	ctx context.Context,
	repo biz.EnvironmentRepo,
	backend chan<- postgresBackend,
	cmd biz.UpdateEnvironmentCmd,
) error {
	transactional, err := repo.Begin(ctx)
	if err != nil {
		backend <- postgresBackend{err: err}
		return err
	}
	transaction := transactional.GetTx()
	if transaction == nil {
		err := errors.New("environment transaction has no database transaction")
		backend <- postgresBackend{err: err}
		return err
	}
	txRepo := transactional.Unwrap()
	concrete, ok := txRepo.(*environmentRepo)
	if !ok {
		err := fmt.Errorf("unexpected environment transaction repository %T", txRepo)
		backend <- postgresBackend{err: err}
		_ = transaction.Rollback()
		return err
	}
	pid, err := postgresBackendPID(ctx, concrete.client)
	backend <- postgresBackend{pid: pid, err: err}
	if err != nil {
		_ = transaction.Rollback()
		return err
	}
	if _, err := txRepo.Update(ctx, cmd); err != nil {
		_ = transaction.Rollback()
		return err
	}
	return transaction.Commit()
}

func postgresBackendPID(ctx context.Context, client *enterpriseent.Client) (int, error) {
	var pids []int
	err := client.Environment.Query().Limit(1).
		Aggregate(func(*entsql.Selector) string { return "pg_backend_pid()" }).
		Scan(ctx, &pids)
	if err != nil {
		return 0, err
	}
	if len(pids) != 1 {
		return 0, fmt.Errorf("expected one PostgreSQL backend PID, got %d", len(pids))
	}
	return pids[0], nil
}

func waitForPostgresLock(ctx context.Context, client basedata.EnterpriseClient, pid int) error {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var waiting []bool
		expression := fmt.Sprintf(
			"EXISTS (SELECT 1 FROM pg_stat_activity WHERE pid = %d AND wait_event_type = 'Lock')",
			pid,
		)
		err := (*enterpriseent.Client)(client).Environment.Query().Limit(1).
			Aggregate(func(*entsql.Selector) string { return expression }).
			Scan(ctx, &waiting)
		if err != nil {
			return err
		}
		if len(waiting) == 1 && waiting[0] {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for PostgreSQL backend %d to block on a lock: %w", pid, ctx.Err())
		case <-ticker.C:
		}
	}
}

// The pool bound is held by a row lock that SQLite ignores, so every other test
// of it proves only the arithmetic. This one puts real contention on a real
// engine: deployments that are already holding a share all race to raise it,
// and the sum of what they hold afterwards may not pass the pool. Without the
// lock each transaction reads the same total and both writes land.
func verifyConcurrentPoolAdmission(t *testing.T, client basedata.EnterpriseClient) {
	t.Helper()
	pool := milliCPU(2)
	parked := milliCPU(0.1)
	wanted := milliCPU(1)
	const racers = 4

	now := time.Now().UTC()
	environment := &biz.Environment{
		ID:                 uuid.New(),
		Name:               "pool-" + uuid.NewString(),
		Mode:               appdeploy.EnvironmentModeIsolated,
		Backend:            appdeploy.EnvironmentBackendKubernetes,
		Namespace:          "pool-" + uuid.NewString(),
		CPUPool:            pool,
		Status:             appdeploy.EnvironmentStatusReady,
		AssignmentRevision: 1,
		Version:            1,
		CreatedBy:          uuid.New(),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	require.NoError(t, createEnvironmentInTx(t.Context(), NewEnvironmentRepo(client), environment, seedCPUQuota))

	entClient := (*enterpriseent.Client)(client)
	deployments := NewDeploymentRepo(client, nil)
	ids := make([]uuid.UUID, 0, racers)
	for range racers {
		deployment := biz.NewDeployment(biz.DeploymentRef{
			TenantID:      uuid.New(),
			AppID:         uuid.New(),
			EnvironmentID: environment.ID,
		}, now)
		require.NoError(t, basedata.WithTx(t.Context(), deployments, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
			return txDeployments.Create(ctx, deployment)
		}))
		// Only a deployment that is serving holds a share, and only shares that
		// are held are summed -- so the bound has nothing to bind until these
		// occupy the pool.
		require.NoError(t, entClient.Deployment.UpdateOneID(deployment.ID).
			SetIsolatedCPU(parked).
			SetServingRevisionID(uuid.New()).
			Exec(t.Context()))
		ids = append(ids, deployment.ID)
	}

	start := make(chan struct{})
	results := make(chan error, racers)
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := setDeploymentResourcesInTx(
				t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{
					EnvironmentID: environment.ID,
					DeploymentID:  id,
					IsolatedCPU:   wanted,
				}, seedCPUQuota)
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	var admitted int
	for err := range results {
		switch {
		case err == nil:
			admitted++
		case errors.Is(err, biz.ErrEnvironmentCPUPoolExhausted):
		default:
			require.NoError(t, err)
		}
	}

	held, err := deploymentCPUAllocated(t.Context(), entClient, environment.ID)
	require.NoError(t, err)
	require.LessOrEqual(t, held, pool,
		"%d of %d racers were admitted and the pool now holds %v of %v", admitted, racers, held, pool)
	require.Positive(t, admitted, "a pool with room admitted nobody")
}

func verifyConcurrentCPUQuota(t *testing.T, environments biz.EnvironmentRepo) {
	t.Helper()
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			now := time.Now().UTC()
			results <- createEnvironmentInTx(t.Context(), environments, &biz.Environment{
				ID:                 uuid.New(),
				Name:               "quota-" + uuid.NewString(),
				Mode:               appdeploy.EnvironmentModeIsolated,
				Backend:            appdeploy.EnvironmentBackendKubernetes,
				Namespace:          "quota-" + uuid.NewString(),
				CPUPool:            milliCPU(4),
				Status:             appdeploy.EnvironmentStatusReady,
				AssignmentRevision: 1,
				Version:            1,
				CreatedBy:          uuid.New(),
				CreatedAt:          now,
				UpdatedAt:          now,
			}, milliCPU(7))
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	var accepted, rejected int
	for err := range results {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, biz.ErrAppRunnerEnvCPULimitExceeded):
			rejected++
		default:
			require.NoError(t, err)
		}
	}
	require.Equal(t, 1, accepted)
	require.Equal(t, 1, rejected)
}
