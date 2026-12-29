package biz

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
)

type detailSummary struct {
	name           string
	status         AppDeploymentStatus
	versionNumber  int32
	versionsBehind *uint32
	deployedAt     *time.Time
}

func summarizeDetail(detail *AppCatalogDetail) []detailSummary {
	out := make([]detailSummary, 0, len(detail.Deployments))
	for _, deployment := range detail.Deployments {
		summary := detailSummary{
			name:           "built-in",
			status:         deployment.Status,
			versionsBehind: deployment.VersionsBehind,
			deployedAt:     deployment.DeployedAt,
		}
		if !deployment.BuiltIn() {
			summary.name = deployment.Environment.Name
		}
		if deployment.Version != nil && deployment.Version.VersionNumber != nil {
			summary.versionNumber = *deployment.Version.VersionNumber
		}
		out = append(out, summary)
	}
	return out
}

func publishedVersion(number int32) *workflow.DifyWorkflow {
	return &workflow.DifyWorkflow{
		ID:            uuid.NewString(),
		Version:       time.Date(2026, 1, int(number), 0, 0, 0, 0, time.UTC).String(),
		VersionNumber: &number,
	}
}

func servingState(version *workflow.DifyWorkflow, finalizedAt time.Time) DeploymentState {
	return DeploymentState{ServingRevision: &DeploymentRevision{
		Status:      appdeploy.RevisionStatusApplied,
		Target:      &DeploymentTarget{ArtifactID: uuid.New(), SourceVersionID: uuid.MustParse(version.ID)},
		FinalizedAt: &finalizedAt,
	}}
}

func behind(n uint32) *uint32 { return &n }

// builtInDetail is a published app whose built-in environment serves version number of count.
func builtInDetail(row *AppCatalogRow, number int32, count uint32, publishedAt time.Time) *AppCatalogSourceDetail {
	row.BuiltIn.Published = true
	return &AppCatalogSourceDetail{
		AppCatalogRow: row,
		Version:       &ConsoleWorkflowVersion{ID: uuid.New(), VersionNumber: &number, CreatedAt: publishedAt},
		VersionCount:  count,
		PublishedAt:   &publishedAt,
	}
}

func TestAppCatalogGetReportsWhatDifyDoesNotShowAsNotFound(t *testing.T) {
	appID := uuid.New()
	source := &fakeCatalogSource{}

	_, err := newAppCatalogForTest(source).Get(t.Context(), appID)
	require.ErrorIs(t, err, ErrAppNotFound)
	require.Equal(t, []uuid.UUID{appID}, source.got)
}

func TestAppCatalogGetPlacesEveryLiveEnvironmentAgainstTheNewestVersion(t *testing.T) {
	day := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	staging := catalogEnvironment("staging", day)
	prod := catalogEnvironment("prod", day.Add(time.Hour))
	test := catalogEnvironment("test", day.Add(2*time.Hour))
	canary := catalogEnvironment("canary", day.Add(3*time.Hour))
	v10, v11, v12 := publishedVersion(10), publishedVersion(11), publishedVersion(12)
	draft := &workflow.DifyWorkflow{ID: uuid.NewString(), Version: "draft"}
	appID := uuid.New()
	releasedAt := day.Add(-time.Hour)
	stagingAt, prodAt := day.Add(4*time.Hour), day.Add(5*time.Hour)

	ledger := newAppCatalogLedger(staging, prod, test, canary)
	ledger.record(appID, staging, appdeploy.InstanceStateRunning, servingState(v12, stagingAt))
	ledger.record(appID, prod, appdeploy.InstanceStateRunning, servingState(v10, prodAt))
	ledger.deploy(appID, test, appdeploy.InstanceStateUndeployed, &DeploymentOperation{
		Type:   DeploymentOperationTypeUndeploy,
		Status: DeploymentOperationStatusSucceeded,
	})
	ledger.deploy(appID, canary, appdeploy.InstanceStateUndeployed, failedDeploy())
	row := ledger.row(appID, "support-bot", true)
	row.Mode = "advanced-chat"
	uc := ledger.usecase(&fakeCatalogSource{detail: builtInDetail(row, 11, 12, releasedAt)})
	uc.versions = &fakeAppVersionReader{versions: []*workflow.DifyWorkflow{draft, v12, v11, v10}}

	detail, err := uc.Get(t.Context(), appID)
	require.NoError(t, err)
	require.Equal(t, "support-bot", detail.Name)
	require.Equal(t, []detailSummary{
		{name: "built-in", status: AppDeploymentStatusRunning, versionNumber: 11, versionsBehind: behind(1), deployedAt: &releasedAt},
		{name: "staging", status: AppDeploymentStatusRunning, versionNumber: 12, versionsBehind: behind(0), deployedAt: &stagingAt},
		{name: "prod", status: AppDeploymentStatusRunning, versionNumber: 10, versionsBehind: behind(2), deployedAt: &prodAt},
		{name: "canary", status: AppDeploymentStatusFailed},
	}, summarizeDetail(detail))
	require.Len(t, detail.Environments, len(detail.Deployments), "the summary and the cards are one reading")
}

func TestAppCatalogGetLeavesTheLagUnknownWhenTheHistoryCannotPlaceIt(t *testing.T) {
	publishedAt := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	for name, detail := range map[string]*AppCatalogSourceDetail{
		"unnumbered": func() *AppCatalogSourceDetail {
			d := builtInDetail(&AppCatalogRow{ID: uuid.New()}, 0, 3, publishedAt)
			d.Version.VersionNumber = nil
			return d
		}(),
		"numbered past the history": builtInDetail(&AppCatalogRow{ID: uuid.New()}, 5, 3, publishedAt),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := newAppCatalogForTest(&fakeCatalogSource{detail: detail}).Get(t.Context(), detail.ID)
			require.NoError(t, err)
			require.Nil(t, got.Deployments[0].VersionsBehind)
		})
	}
}

func TestAppCatalogGetShowsNoBuiltInForAnUnpublishedApp(t *testing.T) {
	row := &AppCatalogRow{ID: uuid.New(), WorkspaceID: uuid.New(), Mode: "chat"}
	versions := &fakeAppVersionReader{}
	uc := newAppCatalogForTest(&fakeCatalogSource{detail: &AppCatalogSourceDetail{AppCatalogRow: row}})
	uc.versions = versions

	detail, err := uc.Get(t.Context(), row.ID)
	require.NoError(t, err)
	require.Empty(t, detail.Deployments)
	require.False(t, versions.called, "no managed environment needs the version history")
}

func TestAppCatalogGetFailsWhenAPartCannotBeRead(t *testing.T) {
	readFailed := errors.New("connection refused")
	prod := catalogEnvironment("prod", time.Now())
	appID := uuid.New()

	t.Run("dify", func(t *testing.T) {
		_, err := newAppCatalogForTest(&fakeCatalogSource{getErr: readFailed}).Get(t.Context(), appID)
		require.ErrorIs(t, err, readFailed)
	})
	t.Run("versions", func(t *testing.T) {
		ledger := newAppCatalogLedger(prod)
		ledger.deploy(appID, prod, appdeploy.InstanceStateRunning, nil)
		uc := ledger.usecase(&fakeCatalogSource{detail: &AppCatalogSourceDetail{AppCatalogRow: ledger.row(appID, "app", false)}})
		uc.versions = &fakeAppVersionReader{err: readFailed}
		_, err := uc.Get(t.Context(), appID)
		require.ErrorIs(t, err, readFailed)
	})
}

func TestAppCatalogGetReadsEachEnvironmentsOwnAccess(t *testing.T) {
	day := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	staging := catalogEnvironment("staging", day)
	prod := catalogEnvironment("prod", day.Add(time.Hour))
	v1 := publishedVersion(1)
	appID := uuid.New()
	ledger := newAppCatalogLedger(staging, prod)
	ledger.record(appID, staging, appdeploy.InstanceStateRunning, servingState(v1, day))
	ledger.record(appID, prod, appdeploy.InstanceStateRunning, servingState(v1, day))
	detail := builtInDetail(ledger.row(appID, "app", true), 1, 1, day)
	detail.Access = AppCatalogAccess{WebAppEnabled: true, WebAppCode: "built-in-code"}
	uc := ledger.usecase(&fakeCatalogSource{detail: detail})
	uc.webApps = &fakeWebAppSettingReader{settings: []*EnvironmentWebAppSetting{
		{EnvironmentID: prod.ID, Enabled: true, AppCode: "prod-code"},
	}}
	uc.apis = &fakeAPISettingReader{settings: []*EnvironmentAPISetting{
		{EnvironmentID: staging.ID, Enabled: true},
	}}

	got, err := uc.Get(t.Context(), appID)
	require.NoError(t, err)
	access := make([]AppCatalogAccess, 0, len(got.Deployments))
	for _, deployment := range got.Deployments {
		access = append(access, deployment.Access)
	}
	require.Equal(t, []AppCatalogAccess{
		{WebAppEnabled: true, WebAppCode: "built-in-code"},
		{APIEnabled: true},
		{WebAppEnabled: true, WebAppCode: "prod-code"},
	}, access)
}

func TestAppCatalogActivityPutsDifysBuiltInCountsFirst(t *testing.T) {
	appID := uuid.New()
	since := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	lastBuiltIn := since.Add(time.Hour)
	prod := AppEnvironmentActivity{EnvironmentID: uuid.NewString(), InvocationCount: 4, ErrorCount: 1}
	uc := newAppCatalogForTest(&fakeCatalogSource{detail: &AppCatalogSourceDetail{
		AppCatalogRow:     &AppCatalogRow{ID: appID, BuiltIn: AppCatalogBuiltInSummary{Invocations: 7}},
		FailedInvocations: 2,
		LastInvokedAt:     &lastBuiltIn,
	}})
	uc.invocations = &fakeInvocationReader{activity: AppActivity{Since: since, Environments: []AppEnvironmentActivity{prod}}}

	activity, err := uc.Activity(t.Context(), appID)
	require.NoError(t, err)
	require.Equal(t, since, activity.Since)
	require.Equal(t, []AppEnvironmentActivity{
		{InvocationCount: 7, ErrorCount: 2, LastInvokedAt: &lastBuiltIn},
		prod,
	}, activity.Environments)
}

func TestAppCatalogActivityLeavesOutABuiltInThatNeverRan(t *testing.T) {
	appID := uuid.New()
	uc := newAppCatalogForTest(&fakeCatalogSource{detail: &AppCatalogSourceDetail{AppCatalogRow: &AppCatalogRow{ID: appID}}})

	activity, err := uc.Activity(t.Context(), appID)
	require.NoError(t, err)
	require.Empty(t, activity.Environments)

	_, err = newAppCatalogForTest(&fakeCatalogSource{}).Activity(t.Context(), appID)
	require.ErrorIs(t, err, ErrAppNotFound)
}
