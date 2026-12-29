package biz_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
)

type appRunnerLogNameFixture struct {
	store        biz.AppRunnerLogNameStore
	environments biz.EnvironmentRepo
}

func newAppRunnerLogNameFixture(t *testing.T) *appRunnerLogNameFixture {
	t.Helper()
	d := newTestData(t)
	dify := newDifyAppTestClient(t)
	return &appRunnerLogNameFixture{
		store:        data.NewAppRunnerLogNameStore(d.enterprise, dify, nil, nil),
		environments: data.NewEnvironmentRepo(d.enterprise),
	}
}

func (f *appRunnerLogNameFixture) seedEnvironment(t *testing.T, id uuid.UUID, name string) {
	t.Helper()
	now := time.Now().UTC()
	environment := &biz.Environment{
		ID:                 id,
		Name:               name,
		Mode:               appdeploy.EnvironmentModeShared,
		Backend:            appdeploy.EnvironmentBackendKubernetes,
		Namespace:          "app-prod",
		CPUPool:            mustMilliCPU(1),
		Status:             appdeploy.EnvironmentStatusReady,
		AssignmentRevision: 1,
		Version:            1,
		CreatedBy:          uuid.New(),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	createEnvironmentInTx(t, f.environments, environment, seedCPUQuota)
}

type failingAppRunnerLogNameStore struct {
	biz.AppRunnerLogNameStore
	err error
}

func (s failingAppRunnerLogNameStore) Names(ctx context.Context, kind biz.AppRunnerLogNameKind, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	if kind == biz.AppRunnerLogKindEnvironment {
		return nil, s.err
	}
	return s.AppRunnerLogNameStore.Names(ctx, kind, ids)
}

func TestAppRunnerLogNameReader_HappyPathDedup(t *testing.T) {
	f := newAppRunnerLogNameFixture(t)
	envID := uuid.New()
	f.seedEnvironment(t, envID, "prod")
	reader := biz.NewAppRunnerLogNameReader(f.store)

	out, err := reader.Names(t.Context(), []*biz.AppRunnerLogEntry{
		{EnvironmentID: envID.String()},
		{EnvironmentID: envID.String()},
	})
	require.NoError(t, err)
	require.Equal(t, map[string]string{envID.String(): "prod"}, out.Environment)
}

func TestAppRunnerLogNameReader_PartialMiss(t *testing.T) {
	f := newAppRunnerLogNameFixture(t)
	envID := uuid.New()
	reader := biz.NewAppRunnerLogNameReader(f.store)

	out, err := reader.Names(t.Context(), []*biz.AppRunnerLogEntry{{EnvironmentID: envID.String()}})
	require.NoError(t, err)

	_, ok := out.Environment[envID.String()]
	require.False(t, ok, "missing mapping must leave key absent")
}

func TestAppRunnerLogNameReader_InvalidUUIDSkipsRowLeavesOtherNamesRead(t *testing.T) {
	f := newAppRunnerLogNameFixture(t)
	envID := uuid.New()
	f.seedEnvironment(t, envID, "prod")
	reader := biz.NewAppRunnerLogNameReader(f.store)

	out, err := reader.Names(t.Context(), []*biz.AppRunnerLogEntry{
		{EnvironmentID: "not-a-uuid"},
		{EnvironmentID: envID.String()},
	})
	require.NoError(t, err)
	require.Equal(t, "prod", out.Environment[envID.String()])
	_, ok := out.Environment["not-a-uuid"]
	require.False(t, ok, "unparseable id must leave its name unread rather than fail the whole batch")
}

func TestAppRunnerLogNameReader_StoreErrorReturnsError(t *testing.T) {
	f := newAppRunnerLogNameFixture(t)
	storeErr := errors.New("boom")
	store := failingAppRunnerLogNameStore{AppRunnerLogNameStore: f.store, err: storeErr}
	reader := biz.NewAppRunnerLogNameReader(store)

	out, err := reader.Names(t.Context(), []*biz.AppRunnerLogEntry{{EnvironmentID: uuid.NewString()}})

	require.ErrorContains(t, err, "read names")
	require.ErrorIs(t, err, storeErr)
	require.NotNil(t, out.Environment)
	require.Empty(t, out.Environment)
}

func TestAppRunnerLogNameReader_EmptyRowsIsNoop(t *testing.T) {
	f := newAppRunnerLogNameFixture(t)
	reader := biz.NewAppRunnerLogNameReader(f.store)

	out, err := reader.Names(t.Context(), nil)
	require.NoError(t, err)
	require.Empty(t, out.Workspace)
}
