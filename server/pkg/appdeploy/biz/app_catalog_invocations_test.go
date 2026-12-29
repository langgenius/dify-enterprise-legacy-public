package biz

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

type rankedCatalog struct {
	ledger *appCatalogLedger
	source *fakeCatalogSource
	prod   *Environment
}

func newRankedCatalog() *rankedCatalog {
	prod := catalogEnvironment("prod", time.Now())
	return &rankedCatalog{
		ledger: newAppCatalogLedger(prod),
		source: &fakeCatalogSource{},
		prod:   prod,
	}
}

// add keeps the rows newest first, the order the ranking asks Dify for.
func (c *rankedCatalog) add(name string, createdAt time.Time, published bool, builtInCalls int64) uuid.UUID {
	row := c.ledger.row(uuid.New(), name, published)
	row.CreatedAt = createdAt
	row.BuiltIn.Invocations = builtInCalls
	at, _ := slices.BinarySearchFunc(c.source.rows, row, func(a, b *AppCatalogRow) int {
		return b.CreatedAt.Compare(a.CreatedAt)
	})
	c.source.rows = slices.Insert(c.source.rows, at, row)
	return row.ID
}

func (c *rankedCatalog) list(t *testing.T, invocations *fakeInvocationReader, order AppCatalogSortOrder, page int32) (AppCatalogPage, []string) {
	t.Helper()
	uc := c.ledger.usecase(c.source)
	uc.invocations = invocations
	listed, err := uc.List(t.Context(), AppCatalogQuery{
		SortBy:    AppCatalogSortByInvocations,
		SortOrder: order,
		Page:      pagination.PageOption{PageNumber: page, ResultPerPage: 2},
	})
	require.NoError(t, err)
	names := make([]string, 0, len(listed.Items))
	for _, item := range listed.Items {
		names = append(names, item.Name)
	}
	return listed, names
}

func TestAppCatalogRanksByInvocationsWithUndeployedAppsLastEitherWay(t *testing.T) {
	c := newRankedCatalog()
	now := time.Now()
	busy := c.add("busy", now.Add(-4*time.Hour), true, 400)
	quiet := c.add("quiet", now.Add(-3*time.Hour), false, 0)
	c.ledger.deploy(quiet, c.prod, appdeploy.InstanceStateRunning, nil)
	c.add("undeployed", now.Add(-2*time.Hour), false, 999)
	c.add("light", now.Add(-time.Hour), true, 10)
	invocations := &fakeInvocationReader{invocations: AppInvocations{
		busy: {c.prod.ID.String(): 100},
	}}

	listed, first := c.list(t, invocations, AppCatalogSortOrderDescending, 1)
	_, second := c.list(t, invocations, AppCatalogSortOrderDescending, 2)
	require.Equal(t, []string{"busy", "light", "quiet", "undeployed"}, append(first, second...))
	require.Equal(t, int32(4), listed.Total)
	require.Equal(t, int64(500), listed.Items[0].Invocations.Total)

	_, first = c.list(t, invocations, AppCatalogSortOrderAscending, 1)
	_, second = c.list(t, invocations, AppCatalogSortOrderAscending, 2)
	require.Equal(t, []string{"quiet", "light", "busy", "undeployed"}, append(first, second...))
	require.NoError(t, listed.InvocationsErr)
	require.Equal(t, AppInvocations{busy: {c.prod.ID.String(): 100}}, invocations.invocations,
		"merging Dify's counts leaves the ledger's own map alone")
}

func TestAppCatalogBreaksInvocationTiesByNewestSoPagesDoNotDrift(t *testing.T) {
	c := newRankedCatalog()
	now := time.Now()
	c.add("older", now.Add(-2*time.Hour), true, 0)
	c.add("newer", now.Add(-time.Hour), true, 0)
	c.add("never", now.Add(-3*time.Hour), false, 0)
	c.add("never-newer", now, false, 0)

	_, first := c.list(t, &fakeInvocationReader{}, AppCatalogSortOrderAscending, 1)
	_, second := c.list(t, &fakeInvocationReader{}, AppCatalogSortOrderAscending, 2)
	require.Equal(t, []string{"newer", "older", "never-newer", "never"}, append(first, second...))
}

func TestAppCatalogRanksOnlyWhatTheFiltersLetThrough(t *testing.T) {
	c := newRankedCatalog()
	c.add("only", time.Now(), true, 0)
	workspaceID := uuid.New()
	invocations := &fakeInvocationReader{}
	uc := c.ledger.usecase(c.source)
	uc.invocations = invocations

	_, err := uc.List(t.Context(), AppCatalogQuery{
		Search:       "on",
		WorkspaceIDs: []uuid.UUID{workspaceID},
		SortBy:       AppCatalogSortByInvocations,
		SortOrder:    AppCatalogSortOrderAscending,
	})
	require.NoError(t, err)
	require.Equal(t, "on", c.source.received[0].Search)
	require.Equal(t, []uuid.UUID{workspaceID}, c.source.received[0].WorkspaceIDs)
	require.Equal(t, AppCatalogSortByCreatedAt, c.source.received[0].SortBy)
	require.Equal(t, AppCatalogSortOrderDescending, c.source.received[0].SortOrder)
	require.Equal(t, []uuid.UUID{workspaceID}, invocations.received[0].WorkspaceIDs)
	require.Len(t, invocations.received, 1, "the ranking already read every count")
}

func TestAppCatalogFallsBackToNewestFirstWhenCountsCannotBeRead(t *testing.T) {
	c := newRankedCatalog()
	c.add("older", time.Now().Add(-time.Hour), true, 50)
	c.add("newer", time.Now(), true, 1)
	uc := c.ledger.usecase(c.source)
	uc.invocations = &fakeInvocationReader{err: errors.New("logs down")}

	listed, err := uc.List(t.Context(), AppCatalogQuery{
		SortBy:    AppCatalogSortByInvocations,
		SortOrder: AppCatalogSortOrderDescending,
	})
	require.NoError(t, err)
	require.Error(t, listed.InvocationsErr)
	require.Equal(t, []string{"newer", "older"}, itemNames(listed))
	require.Nil(t, listed.Items[0].Invocations)
}

func TestAppCatalogSplitsInvocationsByEveryEnvironmentThatServedCalls(t *testing.T) {
	c := newRankedCatalog()
	retired := catalogEnvironment("retired", time.Now())
	c.ledger.environments.environments = append(c.ledger.environments.environments, retired)
	deployed := c.add("deployed", time.Now(), true, 0)
	c.ledger.deploy(deployed, c.prod, appdeploy.InstanceStateRunning, nil)
	undeployed := c.add("undeployed", time.Now(), false, 3)
	gone := uuid.NewString()
	invocations := &fakeInvocationReader{invocations: AppInvocations{
		deployed: {c.prod.ID.String(): 400, retired.ID.String(): 5, gone: 1},
	}}
	uc := c.ledger.usecase(c.source)
	uc.invocations = invocations

	listed, err := uc.List(t.Context(), AppCatalogQuery{SortBy: AppCatalogSortByName})
	require.NoError(t, err)
	require.ElementsMatch(t, []uuid.UUID{deployed, undeployed}, invocations.received[0].AppIDs)
	byName := map[string]*AppCatalogItem{}
	for _, item := range listed.Items {
		byName[item.Name] = item
	}
	require.Nil(t, byName["undeployed"].Invocations)
	split := byName["deployed"].Invocations
	require.Equal(t, int64(406), split.Total)
	require.Len(t, split.Environments, 4)
	require.Equal(t, AppCatalogEnvironmentInvocations{EnvironmentID: "", Count: 0}, split.Environments[0])
	require.Equal(t, int64(400), split.Environments[1].Count)
	require.Same(t, c.prod, split.Environments[1].Environment)
	extras := map[string]AppCatalogEnvironmentInvocations{}
	for _, extra := range split.Environments[2:] {
		extras[extra.EnvironmentID] = extra
	}
	require.Same(t, retired, extras[retired.ID.String()].Environment)
	require.Nil(t, extras[gone].Environment)
	require.Equal(t, int64(1), extras[gone].Count)
}

func TestAppCatalogTakesBuiltInCallsFromDify(t *testing.T) {
	c := newRankedCatalog()
	appID := c.add("app", time.Now(), true, 7)
	c.ledger.deploy(appID, c.prod, appdeploy.InstanceStateRunning, nil)
	uc := c.ledger.usecase(c.source)
	uc.invocations = &fakeInvocationReader{invocations: AppInvocations{appID: {c.prod.ID.String(): 2}}}

	listed, err := uc.List(t.Context(), AppCatalogQuery{})
	require.NoError(t, err)
	split := listed.Items[0].Invocations
	require.Equal(t, int64(9), split.Total)
	require.Equal(t, AppCatalogEnvironmentInvocations{EnvironmentID: "", Count: 7}, split.Environments[0])
}
