package biz_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/controltoken"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	enterpriseent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
)

const testAppRunnerSigningKey = "test-app-runner-signing-key"

func TestRunnerSessionExchangeTokenBuildsSharedScope(t *testing.T) {
	td := newTestData(t)
	runners := appdeploydata.NewRunnerRepo(td.enterprise)
	runnerID := uuid.New()
	environmentID := uuid.New()
	createExternalEnvironment(t, td, environmentID)
	issued, err := biz.NewRunnerJoinToken(runnerID)
	joinToken, digest := issued.Token, issued.Digest
	require.NoError(t, err)
	getOrCreateRunnerInTx(t, runners, biz.CreateRunnerCmd{
		ID:              runnerID,
		OwnerType:       biz.RunnerOwnerTypeEnvironment,
		OwnerID:         environmentID,
		EnvironmentID:   environmentID,
		Endpoint:        "127.0.0.1:18080",
		JoinTokenDigest: digest,
	})

	uc := newControlUsecase(td, runners)
	token, err := uc.ExchangeToken(t.Context(), joinToken)
	require.NoError(t, err)

	scope, err := controltoken.NewVerifier(controltoken.NewKeySet(testAppRunnerSigningKey)).Verify(token.AccessToken)
	require.NoError(t, err)
	require.Equal(t, runnerID, scope.RunnerID)
	require.Equal(t, environmentID, scope.EnvironmentID)
	require.Equal(t, uuid.Nil, scope.TenantID)
	require.Equal(t, uuid.Nil, scope.DeploymentID)
}

func TestExchangeTokenBuildsDeploymentRunnerScope(t *testing.T) {
	td := newTestData(t)
	deployments := appdeploydata.NewDeploymentRepo(td.enterprise, nil)
	runners := appdeploydata.NewRunnerRepo(td.enterprise)
	tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
	createIsolatedEnvironment(t, td, environmentID)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: environmentID})
	runnerID := uuid.New()
	issued, err := biz.NewRunnerJoinToken(runnerID)
	joinToken, digest := issued.Token, issued.Digest
	require.NoError(t, err)
	getOrCreateRunnerInTx(t, runners, biz.CreateRunnerCmd{
		ID:              runnerID,
		OwnerType:       biz.RunnerOwnerTypeDeployment,
		OwnerID:         deployment.ID,
		EnvironmentID:   environmentID,
		JoinTokenDigest: digest,
	})

	uc := biz.NewRunnerSessionUsecase(
		testAppRunnerSigningKey,
		runners,
		appdeploydata.NewEnvironmentRepo(td.enterprise),
		biz.NewRunnerJoinTokenUsecase(runners),
		deployments,
	)
	token, err := uc.ExchangeToken(t.Context(), joinToken)
	require.NoError(t, err)
	scope, err := controltoken.NewVerifier(controltoken.NewKeySet(testAppRunnerSigningKey)).Verify(token.AccessToken)
	require.NoError(t, err)
	require.Equal(t, tenantID, scope.TenantID)
	require.Equal(t, environmentID, scope.EnvironmentID)
	require.Equal(t, deployment.ID, scope.DeploymentID)
}

func TestExchangeTokenRejectsTokenOfDeletedRunner(t *testing.T) {
	td := newTestData(t)
	runners := appdeploydata.NewRunnerRepo(td.enterprise)
	runnerID := uuid.New()
	environmentID := uuid.New()
	createExternalEnvironment(t, td, environmentID)
	issued, err := biz.NewRunnerJoinToken(runnerID)
	joinToken, digest := issued.Token, issued.Digest
	require.NoError(t, err)
	getOrCreateRunnerInTx(t, runners, biz.CreateRunnerCmd{
		ID:              runnerID,
		OwnerType:       biz.RunnerOwnerTypeEnvironment,
		OwnerID:         environmentID,
		EnvironmentID:   environmentID,
		Endpoint:        "127.0.0.1:18080",
		JoinTokenDigest: digest,
	})
	uc := newControlUsecase(td, runners)
	_, err = uc.ExchangeToken(t.Context(), joinToken)
	require.NoError(t, err)

	require.NoError(t, (*enterpriseent.Client)(td.enterprise).Runner.DeleteOneID(runnerID).Exec(t.Context()))

	_, err = uc.ExchangeToken(t.Context(), joinToken)
	require.ErrorIs(t, err, biz.ErrInvalidRunnerJoinToken)
}

func TestExchangeTokenRejectsRotatedJoinTokens(t *testing.T) {
	td := newTestData(t)
	runners := appdeploydata.NewRunnerRepo(td.enterprise)
	runnerID := uuid.New()
	environmentID := uuid.New()
	createExternalEnvironment(t, td, environmentID)
	issued, err := biz.NewRunnerJoinToken(runnerID)
	joinToken, digest := issued.Token, issued.Digest
	require.NoError(t, err)
	getOrCreateRunnerInTx(t, runners, biz.CreateRunnerCmd{
		ID:              runnerID,
		OwnerType:       biz.RunnerOwnerTypeEnvironment,
		OwnerID:         environmentID,
		EnvironmentID:   environmentID,
		Endpoint:        "127.0.0.1:18080",
		JoinTokenDigest: digest,
	})
	joinTokens := biz.NewRunnerJoinTokenUsecase(runners)
	uc := biz.NewRunnerSessionUsecase(
		testAppRunnerSigningKey,
		runners,
		appdeploydata.NewEnvironmentRepo(td.enterprise),
		joinTokens,
		appdeploydata.NewDeploymentRepo(td.enterprise, nil),
	)

	rotated, err := joinTokens.IssueJoinToken(t.Context(), runnerID)
	require.NoError(t, err)
	_, err = uc.ExchangeToken(t.Context(), joinToken)
	require.ErrorIs(t, err, biz.ErrInvalidRunnerJoinToken)
	_, err = uc.ExchangeToken(t.Context(), rotated)
	require.NoError(t, err)
}

func TestExchangeTokenRequiresJoinToken(t *testing.T) {
	td := newTestData(t)
	_, err := newControlUsecase(td, appdeploydata.NewRunnerRepo(td.enterprise)).
		ExchangeToken(t.Context(), "")
	require.ErrorIs(t, err, biz.ErrRunnerJoinTokenRequired)
}

func TestExchangeTokenRejectsFailedAndDeletingEnvironment(t *testing.T) {
	for _, status := range []appdeploy.EnvironmentStatus{
		appdeploy.EnvironmentStatusFailed,
		appdeploy.EnvironmentStatusDeleting,
	} {
		t.Run(status.String(), func(t *testing.T) {
			td := newTestData(t)
			runners := appdeploydata.NewRunnerRepo(td.enterprise)
			environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
			environmentID, runnerID := uuid.New(), uuid.New()
			createExternalEnvironment(t, td, environmentID)
			issued, err := biz.NewRunnerJoinToken(runnerID)
			joinToken, digest := issued.Token, issued.Digest
			require.NoError(t, err)
			getOrCreateRunnerInTx(t, runners, biz.CreateRunnerCmd{
				ID:              runnerID,
				OwnerType:       biz.RunnerOwnerTypeEnvironment,
				OwnerID:         environmentID,
				EnvironmentID:   environmentID,
				Endpoint:        "127.0.0.1:18080",
				JoinTokenDigest: digest,
			})
			require.NoError(t, environments.CASStatus(t.Context(), environmentID, 1, status, "", nil))

			_, err = newControlUsecase(td, runners).ExchangeToken(t.Context(), joinToken)
			require.ErrorIs(t, err, biz.ErrEnvironmentNotReady)
		})
	}
}

type countingRunnerRepo struct {
	biz.RunnerRepo
	gets    int
	touches int
}

func (r *countingRunnerRepo) Get(ctx context.Context, id uuid.UUID) (*biz.Runner, error) {
	r.gets++
	return r.RunnerRepo.Get(ctx, id)
}

func (r *countingRunnerRepo) TouchConnection(ctx context.Context, id uuid.UUID, connectedAt time.Time) error {
	r.touches++
	return r.RunnerRepo.TouchConnection(ctx, id, connectedAt)
}

func TestExchangeTokenReadsRunnerOnceAndRecordsFirstConnectionOnly(t *testing.T) {
	td := newTestData(t)
	runnerID := uuid.New()
	environmentID := uuid.New()
	createExternalEnvironment(t, td, environmentID)
	issued, err := biz.NewRunnerJoinToken(runnerID)
	joinToken, digest := issued.Token, issued.Digest
	require.NoError(t, err)
	runners := &countingRunnerRepo{RunnerRepo: appdeploydata.NewRunnerRepo(td.enterprise)}
	getOrCreateRunnerInTx(t, runners, biz.CreateRunnerCmd{
		ID:              runnerID,
		OwnerType:       biz.RunnerOwnerTypeEnvironment,
		OwnerID:         environmentID,
		EnvironmentID:   environmentID,
		Endpoint:        "127.0.0.1:18080",
		JoinTokenDigest: digest,
	})

	uc := newControlUsecase(td, runners)
	const exchanges = 3
	for range exchanges {
		_, err := uc.ExchangeToken(t.Context(), joinToken)
		require.NoError(t, err)
	}

	require.Equal(t, exchanges, runners.gets)
	require.Equal(t, 1, runners.touches)
	runner, err := runners.RunnerRepo.Get(t.Context(), runnerID)
	require.NoError(t, err)
	require.NotNil(t, runner.LastConnectedAt)
}

func newControlUsecase(td *testData, runners biz.RunnerRepo) *biz.RunnerSessionUsecase {
	return biz.NewRunnerSessionUsecase(
		testAppRunnerSigningKey,
		runners,
		appdeploydata.NewEnvironmentRepo(td.enterprise),
		biz.NewRunnerJoinTokenUsecase(runners),
		appdeploydata.NewDeploymentRepo(td.enterprise, nil),
	)
}

func createExternalEnvironment(t *testing.T, td *testData, environmentID uuid.UUID) {
	t.Helper()
	environment := newExternalEnvironment()
	environment.ID = environmentID
	createEnvironmentInTx(t, appdeploydata.NewEnvironmentRepo(td.enterprise), environment, seedCPUQuota)
}

func createIsolatedEnvironment(t *testing.T, td *testData, environmentID uuid.UUID) {
	t.Helper()
	env := newTestEnvironment(environmentID, "isolated-"+uuid.NewString(), appdeploy.EnvironmentStatusReady)
	env.Mode = appdeploy.EnvironmentModeIsolated
	createEnvironmentInTx(t, appdeploydata.NewEnvironmentRepo(td.enterprise), env, seedCPUQuota)
}
