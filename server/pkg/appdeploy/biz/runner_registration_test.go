package biz_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
)

func TestRunnerRegistrationIssuesAndRotatesJoinToken(t *testing.T) {
	td := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
	runners := appdeploydata.NewRunnerRepo(td.enterprise)
	environment := newExternalEnvironment()
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	joinTokens := biz.NewRunnerJoinTokenUsecase(runners)
	apiKeys := &testAPIKeyRepo{keys: []*biz.APIKey{{Token: "app-route-token"}}}
	routeCache := &recordingRouteCache{}
	uc := biz.NewRunnerRegistrationUsecase(
		environments,
		runners,
		joinTokens,
		biz.NewAPIKeyUsecase(apiKeys, environments, routeCache, discardLogger()),
		"grpc://enterprise:9000",
	)

	registered, err := uc.IssueBundleRegistration(t.Context(), environment.ID, "127.0.0.1:5001")
	require.NoError(t, err)
	require.Equal(t, "grpc://enterprise:9000", registered.ControlEndpoint)
	require.Equal(t, []uuid.UUID{environment.ID}, apiKeys.listedEnvironments)
	require.Equal(t, []string{"app-route-token"}, routeCache.invalidated)
	require.NoError(t, joinTokens.VerifyJoinToken(t.Context(), registered.RunnerID, registered.JoinToken))

	rotated, err := uc.IssueBundleRegistration(t.Context(), environment.ID, "127.0.0.1:5001")
	require.NoError(t, err)
	require.Equal(t, registered.RunnerID, rotated.RunnerID)
	require.ErrorIs(t, joinTokens.VerifyJoinToken(t.Context(), registered.RunnerID, registered.JoinToken), biz.ErrInvalidRunnerJoinToken)
	require.NoError(t, joinTokens.VerifyJoinToken(t.Context(), rotated.RunnerID, rotated.JoinToken))
}

// The k8s provisioner falls through to re-issuing a join token only for
// ErrInvalidRunnerJoinToken, so VerifyJoinToken must keep reporting an unknown
// runner as such. The runner-facing AuthenticateRunner deliberately does not,
// so that a join token cannot be used to probe which runners exist.
func TestJoinTokenLookupsDivergeOnUnknownRunner(t *testing.T) {
	td := newTestData(t)
	runnerID := uuid.New()
	issued, err := biz.NewRunnerJoinToken(runnerID)
	joinToken := issued.Token
	require.NoError(t, err)
	joinTokens := biz.NewRunnerJoinTokenUsecase(appdeploydata.NewRunnerRepo(td.enterprise))

	require.ErrorIs(t, joinTokens.VerifyJoinToken(t.Context(), runnerID, joinToken), biz.ErrRunnerNotFound)
	_, err = joinTokens.AuthenticateRunner(t.Context(), joinToken)
	require.ErrorIs(t, err, biz.ErrInvalidRunnerJoinToken)
}

func TestRunnerRegistrationRejectsKubernetesAndIsolatedEnvironments(t *testing.T) {
	td := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
	runners := appdeploydata.NewRunnerRepo(td.enterprise)
	uc := biz.NewRunnerRegistrationUsecase(
		environments,
		runners,
		biz.NewRunnerJoinTokenUsecase(runners),
		newTestAPIKeyUsecase(t, &testAPIKeyRepo{}),
		"grpc://enterprise:9000",
	)
	for _, environment := range []*biz.Environment{
		func() *biz.Environment {
			env := newExternalEnvironment()
			env.Mode = appdeploy.EnvironmentModeIsolated
			env.Backend = appdeploy.EnvironmentBackendKubernetes
			env.Namespace = "isolated-" + uuid.NewString()
			return env
		}(),
		func() *biz.Environment {
			env := newExternalEnvironment()
			env.Backend = appdeploy.EnvironmentBackendKubernetes
			env.Namespace = "kubernetes-" + uuid.NewString()
			return env
		}(),
	} {
		environment.Name += "-" + environment.ID.String()
		createEnvironmentInTx(t, environments, environment, seedCPUQuota)
		_, err := uc.IssueBundleRegistration(t.Context(), environment.ID, "127.0.0.1:5001")
		require.ErrorIs(t, err, biz.ErrRunnerRegistrationNotAllowed)
	}
}

// Two concurrent downloads both read an unregistered runner; the one that loses
// the join-token digest CAS must still leave with a bundle by rotating, the
// same way it would have if it had lost the race one step earlier.
func TestDockerComposeBundleRotatesAfterLosingJoinTokenDigestRace(t *testing.T) {
	td := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
	runners := &digestRaceRunnerRepo{RunnerRepo: appdeploydata.NewRunnerRepo(td.enterprise)}
	environment := newExternalEnvironment()
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	registrations := biz.NewRunnerRegistrationUsecase(
		environments,
		runners,
		biz.NewRunnerJoinTokenUsecase(runners),
		newTestAPIKeyUsecase(t, &testAPIKeyRepo{}),
		"grpc://enterprise:9000",
	)
	bundles := biz.NewDockerComposeBundleUsecase(environments, registrations, biz.DockerComposeRuntimeSettings{
		Image:                 "langgenius/dify-app-runner:1.0.0",
		InnerSecret:           "inner-secret",
		CodeExecutionEndpoint: "http://dify-sandbox:8194",
		CodeExecutionAPIKey:   "sandbox-key",
		ReconcileIntervalSec:  10,
	})

	bundle, err := bundles.Create(t.Context(), environment.ID, "dify_default")

	require.NoError(t, err)
	require.NotEmpty(t, bundle.Archive)
	require.True(t, runners.raced)
}

// digestRaceRunnerRepo lets a concurrent caller win the digest CAS once, so the
// next write hits the real repo's zero-rows path.
type digestRaceRunnerRepo struct {
	biz.RunnerRepo
	raced bool
}

func (r *digestRaceRunnerRepo) InitializeJoinTokenDigest(ctx context.Context, id uuid.UUID, digest string) error {
	if !r.raced {
		r.raced = true
		issued, err := biz.NewRunnerJoinToken(id)
		winnerDigest := issued.Digest
		if err != nil {
			return err
		}
		if err := r.RunnerRepo.InitializeJoinTokenDigest(ctx, id, winnerDigest); err != nil {
			return err
		}
	}
	return r.RunnerRepo.InitializeJoinTokenDigest(ctx, id, digest)
}

func TestRunnerRegistrationRejectsInvalidEndpoint(t *testing.T) {
	td := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
	runners := appdeploydata.NewRunnerRepo(td.enterprise)
	environment := newExternalEnvironment()
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	uc := biz.NewRunnerRegistrationUsecase(
		environments,
		runners,
		biz.NewRunnerJoinTokenUsecase(runners),
		newTestAPIKeyUsecase(t, &testAPIKeyRepo{}),
		"grpc://enterprise:9000",
	)

	_, err := uc.IssueBundleRegistration(t.Context(), environment.ID, "http://127.0.0.1:5001")
	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

func TestRunnerRegistrationRetriesAfterRouteInvalidationFailure(t *testing.T) {
	td := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
	runners := appdeploydata.NewRunnerRepo(td.enterprise)
	environment := newExternalEnvironment()
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	apiKeys := &testAPIKeyRepo{listByEnvironmentErr: errBoom}
	uc := biz.NewRunnerRegistrationUsecase(
		environments,
		runners,
		biz.NewRunnerJoinTokenUsecase(runners),
		newTestAPIKeyUsecase(t, apiKeys),
		"grpc://enterprise:9000",
	)

	_, err := uc.IssueBundleRegistration(t.Context(), environment.ID, "127.0.0.1:5001")
	require.ErrorIs(t, err, errBoom)
	runner, err := runners.GetByOwner(t.Context(), biz.RunnerOwnerTypeEnvironment, environment.ID)
	require.NoError(t, err)
	require.Empty(t, runner.JoinTokenDigest)

	apiKeys.listByEnvironmentErr = nil
	registered, err := uc.IssueBundleRegistration(t.Context(), environment.ID, "127.0.0.1:5001")
	require.NoError(t, err)
	require.Equal(t, runner.ID, registered.RunnerID)
	require.NoError(t, biz.NewRunnerJoinTokenUsecase(runners).VerifyJoinToken(
		t.Context(),
		registered.RunnerID,
		registered.JoinToken,
	))
}

func newExternalEnvironment() *biz.Environment {
	now := time.Now().UTC()
	return &biz.Environment{
		ID:                 uuid.New(),
		Name:               "external",
		Mode:               appdeploy.EnvironmentModeShared,
		Backend:            appdeploy.EnvironmentBackendExternal,
		CPUPool:            mustMilliCPU(1),
		Status:             appdeploy.EnvironmentStatusReady,
		AssignmentRevision: 1,
		Version:            1,
		CreatedBy:          uuid.New(),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
}
