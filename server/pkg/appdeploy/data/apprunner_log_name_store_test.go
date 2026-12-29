package data

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
)

func TestAppRunnerLogNameStore_AccountNames(t *testing.T) {
	td, logger := newTestData(t)
	now := time.Now().UTC()
	member, err := (*difyent.Client)(td.DifyClient()).DifyAccount.Create().
		SetEmail(uuid.NewString() + "@example.com").
		SetName("Ada").
		SetPassword("password").
		SetPasswordSalt("salt").
		SetInterfaceLanguage("en-US").
		SetInterfaceTheme("light").
		SetTimezone("UTC").
		SetInitializedAt(now).
		SetStatus(account.MemberStatusActive.String()).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		SetLastActiveAt(now).
		Save(t.Context())
	require.NoError(t, err)
	members := account.NewMemberRepo(
		td.DifyClient(),
		td.EnterpriseClient(),
		td.driver,
		logger,
	)
	store := NewAppRunnerLogNameStore(td.EnterpriseClient(), td.DifyClient(), nil, members)

	got, err := store.AccountNames(t.Context(), []uuid.UUID{member.ID})
	require.NoError(t, err)
	require.Equal(t, "Ada", got[member.ID])
}

func TestAppRunnerLogNameStore_EnvironmentNames(t *testing.T) {
	td, _ := newTestData(t)
	ctx := context.Background()

	env := newEnvironment()
	env.Name = "prod"
	require.NoError(t, createEnvironmentInTx(ctx, NewEnvironmentRepo(td.EnterpriseClient()), env, seedCPUQuota))

	store := NewAppRunnerLogNameStore(td.EnterpriseClient(), td.DifyClient(), nil, nil)
	got, err := store.Names(ctx, biz.AppRunnerLogKindEnvironment, []uuid.UUID{env.ID})
	require.NoError(t, err)
	require.Equal(t, "prod", got[env.ID])
}

func TestAppRunnerLogNameStore_EnvironmentNames_EmptyIDsIsNoop(t *testing.T) {
	td, _ := newTestData(t)
	store := NewAppRunnerLogNameStore(td.EnterpriseClient(), td.DifyClient(), nil, nil)
	got, err := store.Names(context.Background(), biz.AppRunnerLogKindEnvironment, nil)
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestAppRunnerLogNameStore_AppNames_ResolvesOperationsThenDify(t *testing.T) {
	tests := map[string]struct {
		operationName string
		difyName      string
		wantName      string
		wantFound     bool
	}{
		"operation remains authoritative": {
			operationName: "deployed name",
			difyName:      "Dify name",
			wantName:      "deployed name",
			wantFound:     true,
		},
		"Dify fills operation gap": {
			difyName:  "built-in app",
			wantName:  "built-in app",
			wantFound: true,
		},
		"missing in both remains unresolved": {},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			td, _ := newTestData(t)
			createDifyAppSiteTables(t, td.sqlDB)
			appID := uuid.New()
			if test.operationName != "" {
				operations := NewDeploymentOperationRepo(td.EnterpriseClient())
				require.NoError(t, operations.CreateProcessing(t.Context(), newAppNamedOperation(appID, test.operationName)))
			}
			if test.difyName != "" {
				_, err := (*difyent.Client)(td.DifyClient()).DifyApp.Create().
					SetID(appID).
					SetTenantID(uuid.New()).
					SetName(test.difyName).
					SetMode("workflow").
					Save(t.Context())
				require.NoError(t, err)
			}

			store := NewAppRunnerLogNameStore(td.EnterpriseClient(), td.DifyClient(), nil, nil)
			got, err := store.Names(t.Context(), biz.AppRunnerLogKindApp, []uuid.UUID{appID})
			require.NoError(t, err)
			gotName, found := got[appID]
			require.Equal(t, test.wantFound, found)
			require.Equal(t, test.wantName, gotName)
		})
	}
}

// An app that has been undeployed keeps no revision pointer, but its operations
// still name it, so logs written before or after the undeploy stay readable.
func TestAppRunnerLogNameStore_AppNames_SurvivesUndeploy(t *testing.T) {
	td, _ := newTestData(t)
	ctx := context.Background()
	operations := NewDeploymentOperationRepo(td.EnterpriseClient())
	appID := uuid.New()

	older := newAppNamedOperation(appID, "old name")
	older.RequestedAt = time.Now().UTC().Add(-time.Hour)
	require.NoError(t, operations.CreateProcessing(ctx, older))
	require.NoError(t, operations.CreateProcessing(ctx, newAppNamedOperation(appID, "current name")))

	store := NewAppRunnerLogNameStore(td.EnterpriseClient(), td.DifyClient(), nil, nil)
	got, err := store.Names(ctx, biz.AppRunnerLogKindApp, []uuid.UUID{appID})
	require.NoError(t, err)
	require.Equal(t, "current name", got[appID], "the most recent operation names the app")
}

func newAppNamedOperation(appID uuid.UUID, appName string) *biz.DeploymentOperation {
	operation := newProcessingDeploymentOperation(time.Now().UTC())
	operation.AppID, operation.AppName = appID, appName
	return operation
}

func TestAppRunnerLogNameStore_UnknownKindErrors(t *testing.T) {
	td, _ := newTestData(t)
	store := NewAppRunnerLogNameStore(td.EnterpriseClient(), td.DifyClient(), nil, nil)

	_, err := store.Names(context.Background(), biz.AppRunnerLogNameKind(99), []uuid.UUID{uuid.New()})
	require.ErrorContains(t, err, "unknown kind")
}
