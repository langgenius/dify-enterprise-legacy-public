package data

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/access"
	appdeploy "github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/apikey"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/apprunnerlog"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deployment"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentrevision"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentapisetting"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentwebappacl"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentwebappsetting"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/pinnedconversation"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/revisioncredentialref"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/revisionenvvalue"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/runner"
)

type deletionCleanupFixture struct {
	appID           uuid.UUID
	deploymentID    uuid.UUID
	revisionID      uuid.UUID
	runnerID        uuid.UUID
	envValueID      uuid.UUID
	credentialID    uuid.UUID
	apiKeyID        uuid.UUID
	apiSettingID    uuid.UUID
	webAppSettingID uuid.UUID
	subjectID       uuid.UUID
	logID           uuid.UUID
	pinID           uuid.UUID
	token           string
}

func TestDeletionCleanupRepoDeleteByAppRemovesTargetAndKeepsForeignScope(t *testing.T) {
	d, _ := newTestData(t)
	client := (*enterprise_ent.Client)(d.EnterpriseClient())
	repo := NewDeletionCleanupRepo(d.EnterpriseClient())
	tenantID := uuid.New()
	target := seedDeletionCleanupFixture(t, client, tenantID, uuid.New())
	foreign := seedDeletionCleanupFixture(t, client, tenantID, uuid.New())

	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txCleanup biz.DeletionCleanupTxRepo) error {
		return txCleanup.DeleteByApp(ctx, tenantID, target.appID)
	}))
	assertDeletionCleanupRowsExist(t, client, target, false)
	assertDeletionCleanupRowsExist(t, client, foreign, true)
}

func TestDeletionCleanupRepoDeleteByTenantKeepsOtherTenant(t *testing.T) {
	d, _ := newTestData(t)
	client := (*enterprise_ent.Client)(d.EnterpriseClient())
	repo := NewDeletionCleanupRepo(d.EnterpriseClient())
	tenantID := uuid.New()
	target := seedDeletionCleanupFixture(t, client, tenantID, uuid.New())
	foreign := seedDeletionCleanupFixture(t, client, uuid.New(), uuid.New())

	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txCleanup biz.DeletionCleanupTxRepo) error {
		return txCleanup.DeleteByTenant(ctx, tenantID)
	}))
	assertDeletionCleanupRowsExist(t, client, target, false)
	assertDeletionCleanupRowsExist(t, client, foreign, true)
}

func seedDeletionCleanupFixture(t *testing.T, client *enterprise_ent.Client, tenantID, appID uuid.UUID) deletionCleanupFixture {
	t.Helper()
	fixture := deletionCleanupFixture{
		appID:           appID,
		deploymentID:    uuid.New(),
		revisionID:      uuid.New(),
		runnerID:        uuid.New(),
		envValueID:      uuid.New(),
		credentialID:    uuid.New(),
		apiKeyID:        uuid.New(),
		apiSettingID:    uuid.New(),
		webAppSettingID: uuid.New(),
		subjectID:       uuid.New(),
		logID:           uuid.New(),
		pinID:           uuid.New(),
		token:           "app-" + uuid.NewString(),
	}
	environmentID := uuid.New()
	now := time.Now().UTC()
	deploymentState := biz.NewDeployment(biz.DeploymentRef{
		TenantID:      tenantID,
		AppID:         appID,
		EnvironmentID: environmentID,
	}, now)
	require.NoError(t, client.Deployment.Create().
		SetID(fixture.deploymentID).
		SetTenantID(tenantID).
		SetAppID(appID).
		SetEnvironmentID(environmentID).
		SetAdmission(deployment.AdmissionOPEN).
		SetGeneration(0).
		SetIsolatedCPU(deploymentState.IsolatedCPU).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		Exec(t.Context()))
	require.NoError(t, client.DeploymentRevision.Create().
		SetID(fixture.revisionID).
		SetDeploymentID(fixture.deploymentID).
		SetOperationID(uuid.New()).
		SetStatus(appdeploy.RevisionStatusReady).
		Exec(t.Context()))
	require.NoError(t, client.RevisionEnvValue.Create().
		SetID(fixture.envValueID).
		SetRevisionID(fixture.revisionID).
		SetKey("KEY").
		SetValueType(appdeploy.EnvVarValueTypeString).
		SetValueSource(appdeploy.EnvVarValueSourceConfigured).
		SetPlaintextValue("value").
		Exec(t.Context()))
	require.NoError(t, client.RevisionCredentialRef.Create().
		SetID(fixture.credentialID).
		SetRevisionID(fixture.revisionID).
		SetSlotKey("model").
		SetProviderID("provider").
		SetCategory(appdeploy.PluginCategoryModel).
		SetCredentialID(uuid.New()).
		Exec(t.Context()))
	require.NoError(t, client.Runner.Create().
		SetID(fixture.runnerID).
		SetOwnerType(runner.OwnerTypeDeployment).
		SetOwnerID(fixture.deploymentID).
		SetEnvironmentID(environmentID).
		SetEndpoint("").
		SetJoinTokenDigest("").
		Exec(t.Context()))
	require.NoError(t, client.ApiKey.Create().
		SetID(fixture.apiKeyID).
		SetTenantID(tenantID).
		SetAppID(appID).
		SetEnvironmentID(environmentID).
		SetName("key").
		SetToken(fixture.token).
		SetCreatedBy(uuid.New()).
		Exec(t.Context()))
	require.NoError(t, client.EnvironmentAPISetting.Create().
		SetID(fixture.apiSettingID).
		SetTenantID(tenantID).
		SetAppID(appID).
		SetEnvironmentID(environmentID).
		SetEnabled(true).
		Exec(t.Context()))
	require.NoError(t, client.EnvironmentWebAppSetting.Create().
		SetID(fixture.webAppSettingID).
		SetTenantID(tenantID).
		SetAppID(appID).
		SetEnvironmentID(environmentID).
		SetAppCode(uuid.NewString()).
		SetAccessMode(access.ModePrivate).
		Exec(t.Context()))
	require.NoError(t, client.EnvironmentWebAppACL.Create().
		SetID(fixture.subjectID).
		SetWebAppSettingID(fixture.webAppSettingID).
		SetSubjectType(access.SubjectTypeAccount).
		SetSubjectID(uuid.New()).
		Exec(t.Context()))
	require.NoError(t, client.AppRunnerLog.Create().
		SetID(fixture.logID).
		SetTenantID(tenantID.String()).
		SetAppID(appID).
		SetDeploymentID(fixture.deploymentID.String()).
		SetRevisionID(fixture.revisionID.String()).
		Exec(t.Context()))
	require.NoError(t, client.PinnedConversation.Create().
		SetID(fixture.pinID).
		SetTenantID(tenantID).
		SetAppID(appID).
		SetEnvironmentID(environmentID).
		SetConversationID(uuid.New()).
		SetFromEndUserID(uuid.NewString()).
		SetFromSubjectType("webapp_public").
		Exec(t.Context()))
	return fixture
}

func assertDeletionCleanupRowsExist(t *testing.T, client *enterprise_ent.Client, fixture deletionCleanupFixture, want bool) {
	t.Helper()
	checks := []struct {
		name   string
		exists bool
	}{
		{name: "deployment", exists: client.Deployment.Query().Where(deployment.ID(fixture.deploymentID)).ExistX(t.Context())},
		{name: "deployment revision", exists: client.DeploymentRevision.Query().Where(deploymentrevision.ID(fixture.revisionID)).ExistX(t.Context())},
		{name: "revision env value", exists: client.RevisionEnvValue.Query().Where(revisionenvvalue.ID(fixture.envValueID)).ExistX(t.Context())},
		{name: "revision credential ref", exists: client.RevisionCredentialRef.Query().Where(revisioncredentialref.ID(fixture.credentialID)).ExistX(t.Context())},
		{name: "revision runner", exists: client.Runner.Query().Where(runner.ID(fixture.runnerID)).ExistX(t.Context())},
		{name: "api key", exists: client.ApiKey.Query().Where(apikey.ID(fixture.apiKeyID)).ExistX(t.Context())},
		{name: "environment api setting", exists: client.EnvironmentAPISetting.Query().Where(environmentapisetting.ID(fixture.apiSettingID)).ExistX(t.Context())},
		{name: "environment web app setting", exists: client.EnvironmentWebAppSetting.Query().Where(environmentwebappsetting.ID(fixture.webAppSettingID)).ExistX(t.Context())},
		{name: "environment web app acl", exists: client.EnvironmentWebAppACL.Query().Where(environmentwebappacl.ID(fixture.subjectID)).ExistX(t.Context())},
		{name: "app-runner log", exists: client.AppRunnerLog.Query().Where(apprunnerlog.ID(fixture.logID)).ExistX(t.Context())},
		{name: "conversation pin", exists: client.PinnedConversation.Query().Where(pinnedconversation.ID(fixture.pinID)).ExistX(t.Context())},
	}
	for _, check := range checks {
		require.Equal(t, want, check.exists, check.name)
	}
}
