package biz_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/controltoken"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
)

func newRunnerMaterialUsecase(
	environments biz.EnvironmentRepo,
	deployments biz.DeploymentRepo,
	revisions biz.DeploymentRevisionRepo,
	retirements biz.RevisionRetirementRepo,
	materializer *biz.RuntimeMaterializer,
) *biz.RunnerMaterialUsecase {
	return biz.NewRunnerMaterialUsecase(biz.RunnerMaterialUsecaseParams{
		Environments: environments,
		Deployments:  deployments,
		Revisions:    revisions,
		Operations:   runtimeOperationRepo{},
		Retirements:  retirements,
		Materializer: materializer,
	})
}

type runtimeOperationRepo struct {
	biz.DeploymentOperationRepo
}

func (runtimeOperationRepo) Get(context.Context, uuid.UUID) (*biz.DeploymentOperation, error) {
	version := "test-version"
	return &biz.DeploymentOperation{SourceVersion: &version}, nil
}

type runtimeOperationSourceVersionRepo struct {
	biz.DeploymentOperationRepo
	sourceVersion *string
}

func (r runtimeOperationSourceVersionRepo) Get(context.Context, uuid.UUID) (*biz.DeploymentOperation, error) {
	return &biz.DeploymentOperation{SourceVersion: r.sourceVersion}, nil
}

type runtimeEnvironmentRepo struct {
	biz.EnvironmentRepo
	onSecondGet func()
	getCount    int
}

type runtimeArtifactRepo struct {
	biz.ArtifactRepo
	afterGet func()
}

func (r *runtimeArtifactRepo) Get(ctx context.Context, id uuid.UUID) (*appdeploy.Artifact, error) {
	artifact, err := r.ArtifactRepo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	r.afterGet()
	return artifact, nil
}

func (r *runtimeEnvironmentRepo) Get(ctx context.Context, id uuid.UUID) (*biz.Environment, error) {
	r.getCount++
	if r.getCount == 2 && r.onSecondGet != nil {
		r.onSecondGet()
	}
	return r.EnvironmentRepo.Get(ctx, id)
}

type runtimeCredentialMaterializer struct{}

func (runtimeCredentialMaterializer) Materialize(context.Context, uuid.UUID, []biz.CredentialMaterializationQuery) ([]biz.MaterializedCredential, error) {
	return nil, nil
}

type runtimeCipher struct{}

func (runtimeCipher) Encrypt(_ context.Context, plaintext []byte) ([]byte, error) {
	return plaintext, nil
}

func (runtimeCipher) Decrypt(_ context.Context, ciphertext []byte) ([]byte, error) {
	return ciphertext, nil
}

func TestRunnerMaterialRejectsMaterialsForFailedAndDeletingEnvironment(t *testing.T) {
	for _, status := range []appdeploy.EnvironmentStatus{
		appdeploy.EnvironmentStatusFailed,
		appdeploy.EnvironmentStatusDeleting,
	} {
		t.Run(status.String(), func(t *testing.T) {
			td := newTestData(t)
			environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
			environment := newTestEnvironment(uuid.New(), status.String(), status)
			createEnvironmentInTx(t, environments, environment, seedCPUQuota)
			runtime := newRunnerMaterialUsecase(
				environments,
				appdeploydata.NewDeploymentRepo(td.enterprise, nil),
				appdeploydata.NewDeploymentRevisionRepo(td.enterprise),
				appdeploydata.NewRevisionRetirementRepo(td.enterprise),
				nil,
			)
			scope := biz.RunnerScope{EnvironmentID: environment.ID, RunnerID: uuid.New()}
			ref := biz.AssignedRevisionRef{
				DeploymentID:         uuid.New(),
				RevisionID:           uuid.New(),
				AssignmentGeneration: 1,
			}

			_, err := runtime.FetchRevisionBundle(t.Context(), scope, ref)
			require.ErrorIs(t, err, biz.ErrEnvironmentNotReady)
			_, err = runtime.ResolveRevisionSecrets(t.Context(), scope, ref)
			require.ErrorIs(t, err, biz.ErrEnvironmentNotReady)
		})
	}
}

func TestRunnerMaterialRechecksEnvironmentAfterMaterialization(t *testing.T) {
	for _, tc := range []struct {
		name          string
		afterMaterial func(context.Context, biz.EnvironmentRepo, uuid.UUID) error
		wantErr       bool
	}{
		{
			name: "deleting",
			afterMaterial: func(ctx context.Context, repo biz.EnvironmentRepo, environmentID uuid.UUID) error {
				return repo.CASStatus(ctx, environmentID, 1, appdeploy.EnvironmentStatusDeleting, "", nil)
			},
			wantErr: true,
		},
		{
			name: "ready version changed",
			afterMaterial: func(ctx context.Context, repo biz.EnvironmentRepo, environmentID uuid.UUID) error {
				return repo.CASStatus(ctx, environmentID, 1, appdeploy.EnvironmentStatusReady, "", nil)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			td := newTestData(t)
			environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
			deployments := appdeploydata.NewDeploymentRepo(td.enterprise, nil)
			revisions := appdeploydata.NewDeploymentRevisionRepo(td.enterprise)
			artifacts := appdeploydata.NewArtifactRepo(td.enterprise)
			environment := newTestEnvironment(uuid.New(), tc.name, appdeploy.EnvironmentStatusReady)
			createEnvironmentInTx(t, environments, environment, seedCPUQuota)
			deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
			revision := newTestRevision(deployment.ID, createTestArtifact(t, artifacts, deployment))
			createRevisionInTx(t, revisions, revision)
			admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
				DeploymentID:               deployment.ID,
				ExpectedEnvironmentVersion: environment.Version,
				Transition:                 admitCandidateTransition(t, deployment, revision.ID),
			}, seedCPUQuota)
			deployment, err := deployments.Get(t.Context(), deployment.ID)
			require.NoError(t, err)

			trackedEnvironments := &runtimeEnvironmentRepo{EnvironmentRepo: environments}
			trackedEnvironments.onSecondGet = func() {
				require.NoError(t, tc.afterMaterial(t.Context(), environments, environment.ID))
			}
			materializer := biz.NewRuntimeMaterializer(revisions, artifacts, runtimeCredentialMaterializer{}, runtimeCipher{})
			runtime := newRunnerMaterialUsecase(
				trackedEnvironments,
				deployments,
				revisions,
				appdeploydata.NewRevisionRetirementRepo(td.enterprise),
				materializer,
			)
			assignment, err := runtime.FetchRevisionBundle(t.Context(), biz.RunnerScope{EnvironmentID: environment.ID, RunnerID: uuid.New()}, biz.AssignedRevisionRef{
				DeploymentID:         deployment.ID,
				RevisionID:           revision.ID,
				AssignmentGeneration: deployment.Generation,
			})
			if tc.wantErr {
				require.ErrorIs(t, err, biz.ErrEnvironmentNotReady)
				require.Nil(t, assignment)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, assignment)
			require.Equal(t, "test-version", assignment.SourceVersion)
		})
	}
}

func TestRunnerMaterialRejectsMissingSourceVersion(t *testing.T) {
	td := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(td.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(td.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(td.enterprise)
	environment := newTestEnvironment(uuid.New(), "missing-source-version", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: environment.ID,
	})
	revision := newTestRevision(deployment.ID, createTestArtifact(t, artifacts, deployment))
	createRevisionInTx(t, revisions, revision)
	admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota)
	deployment, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	for _, tc := range []struct {
		name          string
		sourceVersion *string
	}{
		{name: "nil", sourceVersion: nil},
		{name: "blank", sourceVersion: new("  ")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runtime := biz.NewRunnerMaterialUsecase(biz.RunnerMaterialUsecaseParams{
				Environments: environments,
				Deployments:  deployments,
				Revisions:    revisions,
				Operations:   runtimeOperationSourceVersionRepo{sourceVersion: tc.sourceVersion},
				Retirements:  appdeploydata.NewRevisionRetirementRepo(td.enterprise),
				Materializer: biz.NewRuntimeMaterializer(
					revisions,
					artifacts,
					runtimeCredentialMaterializer{},
					runtimeCipher{},
				),
			})

			bundle, err := runtime.FetchRevisionBundle(t.Context(), biz.RunnerScope{
				EnvironmentID: environment.ID,
				RunnerID:      uuid.New(),
			}, biz.AssignedRevisionRef{
				DeploymentID:         deployment.ID,
				RevisionID:           revision.ID,
				AssignmentGeneration: deployment.Generation,
			})

			require.Nil(t, bundle)
			require.ErrorContains(t, err, "deployment operation source version is required")
		})
	}
}

func TestRunnerMaterialRejectsUnauthorizedScope(t *testing.T) {
	td := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(td.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(td.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(td.enterprise)
	environment := newTestEnvironment(uuid.New(), "scope", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	neighbour := newTestEnvironment(uuid.New(), "scope-neighbour", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, neighbour, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	revision := newTestRevision(deployment.ID, createTestArtifact(t, artifacts, deployment))
	createRevisionInTx(t, revisions, revision)
	admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota)
	deployment, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	runtime := newRunnerMaterialUsecase(
		environments,
		deployments,
		revisions,
		appdeploydata.NewRevisionRetirementRepo(td.enterprise),
		biz.NewRuntimeMaterializer(revisions, artifacts, runtimeCredentialMaterializer{}, runtimeCipher{}),
	)
	ref := biz.AssignedRevisionRef{
		DeploymentID:         deployment.ID,
		RevisionID:           revision.ID,
		AssignmentGeneration: deployment.Generation,
	}

	for _, tc := range []struct {
		name  string
		scope biz.RunnerScope
	}{
		{
			name:  "environment that does not own the deployment",
			scope: biz.RunnerScope{EnvironmentID: neighbour.ID, RunnerID: uuid.New()},
		},
		{
			name: "isolated scope bound to another deployment",
			scope: biz.RunnerScope{
				TenantID:      deployment.TenantID,
				EnvironmentID: environment.ID,
				RunnerID:      uuid.New(),
				DeploymentID:  uuid.New(),
			},
		},
		{
			name: "isolated scope bound to another tenant",
			scope: biz.RunnerScope{
				TenantID:      uuid.New(),
				EnvironmentID: environment.ID,
				RunnerID:      uuid.New(),
				DeploymentID:  deployment.ID,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assignment, err := runtime.FetchRevisionBundle(t.Context(), tc.scope, ref)
			require.ErrorIs(t, err, controltoken.ErrInvalidControlTokenScope)
			require.Nil(t, assignment)

			secrets, err := runtime.ResolveRevisionSecrets(t.Context(), tc.scope, ref)
			require.ErrorIs(t, err, controltoken.ErrInvalidControlTokenScope)
			require.Nil(t, secrets)
		})
	}
}

func TestRunnerMaterialRechecksEnvironmentAfterSecretMaterialization(t *testing.T) {
	td := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(td.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(td.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(td.enterprise)
	environment := newTestEnvironment(uuid.New(), "secrets", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	revision := newTestRevision(deployment.ID, createTestArtifact(t, artifacts, deployment))
	createRevisionInTx(t, revisions, revision)
	admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota)
	deployment, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)

	trackedEnvironments := &runtimeEnvironmentRepo{EnvironmentRepo: environments}
	trackedEnvironments.onSecondGet = func() {
		require.NoError(t, environments.CASStatus(
			t.Context(),
			environment.ID,
			environment.Version,
			appdeploy.EnvironmentStatusDeleting,
			"",
			nil,
		))
	}
	materializer := biz.NewRuntimeMaterializer(
		revisions,
		artifacts,
		runtimeCredentialMaterializer{},
		runtimeCipher{},
	)
	runtime := newRunnerMaterialUsecase(
		trackedEnvironments,
		deployments,
		revisions,
		appdeploydata.NewRevisionRetirementRepo(td.enterprise),
		materializer,
	)

	secrets, err := runtime.ResolveRevisionSecrets(
		t.Context(),
		biz.RunnerScope{EnvironmentID: environment.ID, RunnerID: uuid.New()},
		biz.AssignedRevisionRef{
			DeploymentID:         deployment.ID,
			RevisionID:           revision.ID,
			AssignmentGeneration: deployment.Generation,
		},
	)
	require.ErrorIs(t, err, biz.ErrEnvironmentNotReady)
	require.Nil(t, secrets)
}

func TestRunnerMaterialFetchRevisionBundleRejectsRevisionDetachedDuringMaterialization(t *testing.T) {
	td := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(td.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(td.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(td.enterprise)
	environment := newTestEnvironment(uuid.New(), "detached-bundle", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: environment.ID,
	})
	revision := newTestRevision(deployment.ID, createTestArtifact(t, artifacts, deployment))
	createRevisionInTx(t, revisions, revision)
	admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota)
	deployment, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)

	artifactRepo := &runtimeArtifactRepo{ArtifactRepo: artifacts}
	artifactRepo.afterGet = func() {
		transition, transitionErr := deployment.ControlState().ClearCandidate()
		require.NoError(t, transitionErr)
		cleared := clearCandidateInTx(t, deployments, deployment.ID, transition)
		require.True(t, cleared)
	}
	runtime := newRunnerMaterialUsecase(
		environments,
		deployments,
		revisions,
		appdeploydata.NewRevisionRetirementRepo(td.enterprise),
		biz.NewRuntimeMaterializer(revisions, artifactRepo, runtimeCredentialMaterializer{}, runtimeCipher{}),
	)

	bundle, err := runtime.FetchRevisionBundle(t.Context(), biz.RunnerScope{
		EnvironmentID: environment.ID,
		RunnerID:      uuid.New(),
	}, biz.AssignedRevisionRef{
		DeploymentID:         deployment.ID,
		RevisionID:           revision.ID,
		AssignmentGeneration: deployment.Generation,
	})
	require.ErrorIs(t, err, biz.ErrRevisionNotFound)
	require.Nil(t, bundle)
}

func TestRunnerMaterialResolveRevisionSecretsRejectsRevisionDetachedDuringMaterialization(t *testing.T) {
	td := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(td.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(td.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(td.enterprise)
	environment := newTestEnvironment(uuid.New(), "detached-secrets", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	revision := newTestRevision(deployment.ID, createTestArtifact(t, artifacts, deployment))
	createRevisionInTx(t, revisions, revision)
	admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota)
	deployment, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)

	artifactRepo := &runtimeArtifactRepo{ArtifactRepo: artifacts}
	artifactRepo.afterGet = func() {
		transition, transitionErr := deployment.ControlState().ClearCandidate()
		require.NoError(t, transitionErr)
		cleared := clearCandidateInTx(t, deployments, deployment.ID, transition)
		require.True(t, cleared)
	}
	materializer := biz.NewRuntimeMaterializer(revisions, artifactRepo, runtimeCredentialMaterializer{}, runtimeCipher{})
	runtime := newRunnerMaterialUsecase(
		environments,
		deployments,
		revisions,
		appdeploydata.NewRevisionRetirementRepo(td.enterprise),
		materializer,
	)

	secrets, err := runtime.ResolveRevisionSecrets(t.Context(), biz.RunnerScope{
		EnvironmentID: environment.ID,
		RunnerID:      uuid.New(),
	}, biz.AssignedRevisionRef{
		DeploymentID:         deployment.ID,
		RevisionID:           revision.ID,
		AssignmentGeneration: deployment.Generation,
	})
	require.ErrorIs(t, err, biz.ErrRevisionNotFound)
	require.Nil(t, secrets)
}

func TestRunnerMaterialRejectsTargetlessRevisionSecrets(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	undeploy := newTestUndeployRevision(deployment.ID)
	createRevisionInTx(t, revisions, undeploy)
	admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, undeploy.ID),
	}, seedCPUQuota)
	deployment, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	materials := newRunnerMaterialUsecase(
		environments,
		deployments,
		revisions,
		appdeploydata.NewRevisionRetirementRepo(testData.enterprise),
		nil,
	)

	_, err = materials.ResolveRevisionSecrets(t.Context(), biz.RunnerScope{
		EnvironmentID: environment.ID,
		RunnerID:      uuid.New(),
	}, biz.AssignedRevisionRef{
		DeploymentID:         deployment.ID,
		RevisionID:           undeploy.ID,
		AssignmentGeneration: deployment.Generation,
	})
	require.ErrorIs(t, err, biz.ErrRevisionNotFound)
}

func TestRunnerMaterialRejectsRetiredRevision(t *testing.T) {
	fixture := newRunnerFileFixture(t)
	revision := fixture.createRevision(t, &biz.DeploymentTarget{Kind: appdeploy.KindChatflow})
	deployment := fixture.serve(t, revision)
	ref := assignedRevisionOf(deployment, revision)
	retireRevision(t, fixture, ref)
	runtime := newRunnerMaterialUsecase(
		fixture.environments,
		fixture.deployments,
		fixture.revisions,
		fixture.retirements,
		biz.NewRuntimeMaterializer(
			fixture.revisions,
			fixture.artifacts,
			runtimeCredentialMaterializer{},
			runtimeCipher{},
		),
	)
	scope := runnerScopeOf(fixture)

	bundle, err := runtime.FetchRevisionBundle(t.Context(), scope, ref)
	require.ErrorIs(t, err, biz.ErrRevisionRetired)
	require.Nil(t, bundle)

	secrets, err := runtime.ResolveRevisionSecrets(t.Context(), scope, ref)
	require.ErrorIs(t, err, biz.ErrRevisionRetired)
	require.Nil(t, secrets)
}
