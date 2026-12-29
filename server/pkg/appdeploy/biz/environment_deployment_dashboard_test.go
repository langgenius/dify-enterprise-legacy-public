package biz

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type environmentDeployedAppLogRepoStub struct {
	AppRunnerLogRepo
	selector AppRunnerLogSelector
	counts   map[string]int64
}

func (r *environmentDeployedAppLogRepoStub) CountByDeployment(
	_ context.Context,
	selector AppRunnerLogSelector,
) (map[string]int64, error) {
	r.selector = selector
	return r.counts, nil
}

type sourceVersionBacklogStub struct {
	requested []uuid.UUID
	behind    map[uuid.UUID]int32
}

func (r *sourceVersionBacklogStub) CountNewerPublished(
	_ context.Context,
	sourceVersionIDs []uuid.UUID,
) (map[uuid.UUID]int32, error) {
	r.requested = sourceVersionIDs
	return r.behind, nil
}

func TestEnvironmentDeploymentDashboard_ReadsInvocationsAndVersionsBehind(t *testing.T) {
	environmentID := uuid.New()
	currentID, staleID, undeployedID := uuid.New(), uuid.New(), uuid.New()
	currentVersion, staleVersion, goneVersion := uuid.New(), uuid.New(), uuid.New()
	deployed := func(id, sourceVersionID uuid.UUID) *EnvironmentDeployedApp {
		return &EnvironmentDeployedApp{
			Deployment:      &Deployment{ID: id},
			ServingRevision: &DeploymentRevision{Target: &DeploymentTarget{SourceVersionID: sourceVersionID}},
		}
	}
	items := []*EnvironmentDeployedApp{
		deployed(currentID, currentVersion),
		deployed(staleID, staleVersion),
		{Deployment: &Deployment{ID: undeployedID}, ServingRevision: &DeploymentRevision{}},
		deployed(uuid.New(), goneVersion),
	}
	logs := &environmentDeployedAppLogRepoStub{counts: map[string]int64{
		currentID.String(): 12,
		staleID.String():   0,
	}}
	backlog := &sourceVersionBacklogStub{behind: map[uuid.UUID]int32{
		currentVersion: 0,
		staleVersion:   3,
	}}
	usecase := NewEnvironmentDeploymentDashboardUsecase(nil, nil, nil, logs, backlog)

	require.NoError(t, usecase.readRecentInvocations(t.Context(), environmentID, items))
	require.NoError(t, usecase.readVersionBacklog(t.Context(), items))

	require.Equal(t, int64(12), items[0].RecentInvocationCount)
	require.Zero(t, items[1].RecentInvocationCount)
	require.Equal(t, int32(0), *items[0].VersionsBehind, "zero means the app serves the newest version")
	require.Equal(t, int32(3), *items[1].VersionsBehind)
	require.Nil(t, items[2].VersionsBehind, "an undeployed app has no version to place")
	require.Nil(t, items[3].VersionsBehind, "a version Dify no longer has is unknown, not current")

	require.Equal(t, AppRunnerLogScopeManaged, logs.selector.Scope,
		"a built-in run belongs to no environment and cannot count towards one")
	require.Equal(t, []string{environmentID.String()}, logs.selector.EnvironmentIDIn)
	require.Equal(t, RecentActivityWindow, logs.selector.Until.Sub(logs.selector.Since))
	require.ElementsMatch(t,
		[]uuid.UUID{currentVersion, staleVersion, goneVersion}, backlog.requested)
}

func TestSortEnvironmentDeployedApps(t *testing.T) {
	firstID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	secondID := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	thirdID := uuid.MustParse("00000000-0000-0000-0000-000000000003")
	newItems := func() []*EnvironmentDeployedApp {
		return []*EnvironmentDeployedApp{
			{
				Deployment:            &Deployment{AppID: firstID, IsolatedCPU: 500},
				AppName:               "Charlie",
				RecentInvocationCount: 5,
			},
			{
				Deployment:            &Deployment{AppID: secondID, IsolatedCPU: 1500},
				AppName:               "Alpha",
				RecentInvocationCount: 10,
			},
			{
				Deployment:            &Deployment{AppID: thirdID, IsolatedCPU: 1000},
				AppName:               "Bravo",
				RecentInvocationCount: 10,
			},
		}
	}

	tests := map[string]struct {
		sortBy    EnvironmentDeployedAppSortBy
		sortOrder EnvironmentDeployedAppSortOrder
		want      []uuid.UUID
	}{
		"defaults to application name": {
			want: []uuid.UUID{secondID, thirdID, firstID},
		},
		"orders recent invocations descending with stable name ties": {
			sortBy:    EnvironmentDeployedAppSortByRecentInvocationCount,
			sortOrder: EnvironmentDeployedAppSortOrderDescending,
			want:      []uuid.UUID{secondID, thirdID, firstID},
		},
		"orders cpu ascending": {
			sortBy:    EnvironmentDeployedAppSortByCPU,
			sortOrder: EnvironmentDeployedAppSortOrderAscending,
			want:      []uuid.UUID{firstID, thirdID, secondID},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			items := newItems()
			sortEnvironmentDeployedApps(items, tt.sortBy, tt.sortOrder)
			got := make([]uuid.UUID, 0, len(items))
			for _, item := range items {
				got = append(got, item.Deployment.AppID)
			}
			require.Equal(t, tt.want, got)
		})
	}
}

func TestFilterEnvironmentDeployedAppsByAppIDs(t *testing.T) {
	selectedAppID := uuid.New()
	otherAppID := uuid.New()
	items := []*EnvironmentDeployedApp{
		{
			Deployment: &Deployment{AppID: selectedAppID},
			AppName:    "Same name",
		},
		{
			Deployment: &Deployment{AppID: otherAppID},
			AppName:    "Same name",
		},
	}

	got := filterEnvironmentDeployedApps(items, EnvironmentDeployedAppQuery{
		AppIDs: []uuid.UUID{selectedAppID},
	})

	require.Len(t, got, 1)
	require.Equal(t, selectedAppID, got[0].Deployment.AppID)
}

func TestFilterEnvironmentDeployedAppsSearchesApplicationName(t *testing.T) {
	matchedAppID := uuid.New()
	items := []*EnvironmentDeployedApp{
		{
			Deployment:    &Deployment{AppID: matchedAppID},
			AppName:       "Risk Control Engine",
			WorkspaceName: "Operations",
		},
		{
			Deployment:    &Deployment{AppID: uuid.New()},
			AppName:       "Customer Support",
			WorkspaceName: "Risk Control Team",
		},
	}

	got := filterEnvironmentDeployedApps(items, EnvironmentDeployedAppQuery{Search: "risk control"})

	require.Len(t, got, 1)
	require.Equal(t, matchedAppID, got[0].Deployment.AppID)
}

func TestBuildEnvironmentDeployedAppsExcludesUndeployed(t *testing.T) {
	runningID := uuid.New()
	stoppingID := uuid.New()
	undeployedID := uuid.New()
	states := []DeploymentState{
		{Deployment: &Deployment{ID: runningID}},
		{Deployment: &Deployment{ID: stoppingID}},
		{Deployment: &Deployment{ID: undeployedID}},
	}

	items := buildEnvironmentDeployedApps(states, EnvironmentDeploymentNames{}, map[uuid.UUID]appdeploy.InstanceState{
		runningID:    appdeploy.InstanceStateRunning,
		stoppingID:   appdeploy.InstanceStateStopping,
		undeployedID: appdeploy.InstanceStateUndeployed,
	})

	require.Len(t, items, 2)
	require.Equal(t, []uuid.UUID{runningID, stoppingID}, []uuid.UUID{
		items[0].Deployment.ID,
		items[1].Deployment.ID,
	})
}

func TestEnvironmentDeployedAppWorkspacesDeduplicatesAndSorts(t *testing.T) {
	alphaID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	betaID := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	items := []*EnvironmentDeployedApp{
		{Deployment: &Deployment{TenantID: betaID}, WorkspaceName: "Beta"},
		{Deployment: &Deployment{TenantID: alphaID}, WorkspaceName: "alpha"},
		{Deployment: &Deployment{TenantID: alphaID}, WorkspaceName: "alpha"},
	}

	got := environmentDeployedAppWorkspaces(items)

	require.Equal(t, []EnvironmentDeployedAppWorkspace{
		{ID: alphaID, Name: "alpha"},
		{ID: betaID, Name: "Beta"},
	}, got)
}
