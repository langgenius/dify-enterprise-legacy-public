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
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
)

// seedCPUQuota is deliberately far out of reach: the license bound is consulted
// on every claim now, and a test that did not set out to exercise it should
// never trip over it. Tests that do name their own limit.
const seedCPUQuota = 1_000_000

type environmentTestDB struct {
	environments   biz.EnvironmentRepo
	deployments    biz.DeploymentRepo
	revisions      biz.DeploymentRevisionRepo
	artifacts      biz.ArtifactRepo
	runners        biz.RunnerRepo
	operations     biz.DeploymentOperationRepo
	deletion       biz.EnvironmentDeletionRepo
	webAppSettings biz.EnvironmentWebAppSettingRepo
	apiSettings    biz.EnvironmentAPISettingRepo
}

func newEnvironmentTestDB(t *testing.T) *environmentTestDB {
	t.Helper()
	td := newTestData(t)
	return &environmentTestDB{
		environments:   appdeploydata.NewEnvironmentRepo(td.enterprise),
		deployments:    appdeploydata.NewDeploymentRepo(td.enterprise, nil),
		revisions:      appdeploydata.NewDeploymentRevisionRepo(td.enterprise),
		artifacts:      appdeploydata.NewArtifactRepo(td.enterprise),
		runners:        appdeploydata.NewRunnerRepo(td.enterprise),
		operations:     appdeploydata.NewDeploymentOperationRepo(td.enterprise),
		deletion:       appdeploydata.NewEnvironmentDeletionRepo(td.enterprise),
		webAppSettings: appdeploydata.NewEnvironmentWebAppSettingRepo(td.enterprise),
		apiSettings:    appdeploydata.NewEnvironmentAPISettingRepo(td.enterprise),
	}
}

func newTestEnvironment(id uuid.UUID, name string, status appdeploy.EnvironmentStatus) *biz.Environment {
	now := time.Now().UTC()
	return &biz.Environment{
		ID:                 id,
		Name:               name,
		Mode:               appdeploy.EnvironmentModeShared,
		Backend:            appdeploy.EnvironmentBackendKubernetes,
		Namespace:          "dify-" + uuid.NewString(),
		CPUPool:            mustMilliCPU(1),
		Status:             status,
		AssignmentRevision: 1,
		Version:            1,
		CreatedBy:          uuid.New(),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
}

func newExternalTestEnvironment(id uuid.UUID, name string, status appdeploy.EnvironmentStatus) *biz.Environment {
	env := newTestEnvironment(id, name, status)
	env.Backend = appdeploy.EnvironmentBackendExternal
	env.Namespace = ""
	return env
}

func (db *environmentTestDB) createEnvironment(t *testing.T, env *biz.Environment) {
	t.Helper()
	createEnvironmentInTx(t, db.environments, env, seedCPUQuota)
}

func (db *environmentTestDB) fenceEnvironmentDeletion(t *testing.T, environmentID uuid.UUID) {
	t.Helper()
	require.NoError(t, basedata.WithTx(t.Context(), db.deletion, func(ctx context.Context, tx biz.EnvironmentDeletionTxRepo) error {
		_, err := tx.FenceEnvironmentDeletion(ctx, biz.FenceEnvironmentDeletionCmd{
			EnvironmentID: environmentID,
			FinalizedAt:   time.Now().UTC(),
		})
		return err
	}))
}
