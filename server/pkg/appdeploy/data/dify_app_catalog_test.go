package data

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/apiv1"
	difyutils "github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

func newFakeDifyAppCatalog(t *testing.T, status int, body string) (*difyAppCatalog, *http.Request) {
	t.Helper()
	received := &http.Request{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*received = *r.Clone(r.Context())
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	client, err := difyutils.NewClient(server.URL, time.Second, nil)
	require.NoError(t, err)
	return &difyAppCatalog{apps: &apiv1.AppsV1Client{Client: client}}, received
}

func TestDifyAppCatalogListAsksDifyForTheQueryAndReadsItsRows(t *testing.T) {
	appID, workspaceID, creatorID := uuid.New(), uuid.New(), uuid.New()
	catalog, received := newFakeDifyAppCatalog(t, http.StatusOK, `{
		"data": [{
			"id": "`+appID.String()+`", "workspace_id": "`+workspaceID.String()+`", "workspace_name": "Support",
			"created_by": {"id": "`+creatorID.String()+`", "name": "Ada", "email": "ada@example.com"},
			"name": "support-bot", "description": "", "mode": "workflow",
			"icon_type": "emoji", "icon": "🤖", "icon_background": null,
			"created_at": 1767225600, "updated_at": 1767225600,
			"published": true, "invocation_count_24h": 12
		}],
		"has_more": true, "limit": 1, "page": 2, "total": 5
	}`)
	otherWorkspace := uuid.New()

	page, err := catalog.List(t.Context(), biz.AppCatalogSourceQuery{
		Search:       "bot",
		WorkspaceIDs: []uuid.UUID{workspaceID, otherWorkspace},
		Modes:        []string{"workflow", "chat"},
		SortBy:       biz.AppCatalogSortByName,
		SortOrder:    biz.AppCatalogSortOrderAscending,
		Page:         pagination.PageOption{PageNumber: 2, ResultPerPage: 1},
	})
	require.NoError(t, err)
	require.Equal(t, "/inner/api/enterprise/apps", received.URL.Path)
	require.Equal(t, url.Values{
		"name":          {"bot"},
		"workspace_ids": {workspaceID.String(), otherWorkspace.String()},
		"modes":         {"workflow", "chat"},
		"sort_by":       {"name"},
		"sort_order":    {"asc"},
		"page":          {"2"},
		"limit":         {"1"},
	}, received.URL.Query())
	require.EqualValues(t, 5, page.Total)
	require.Equal(t, []*biz.AppCatalogRow{{
		ID:            appID,
		WorkspaceID:   workspaceID,
		WorkspaceName: "Support",
		Creator:       &biz.AppCatalogCreator{ID: creatorID, Name: "Ada", Email: "ada@example.com"},
		Name:          "support-bot",
		Mode:          "workflow",
		IconType:      "emoji",
		Icon:          "🤖",
		CreatedAt:     time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		BuiltIn:       biz.AppCatalogBuiltInSummary{Published: true, Invocations: 12},
	}}, page.Rows)
}

func TestDifyAppCatalogListLeavesUnsetFiltersOut(t *testing.T) {
	catalog, received := newFakeDifyAppCatalog(t, http.StatusOK, `{"data": [], "has_more": false, "limit": 20, "page": 1, "total": 0}`)

	page, err := catalog.List(t.Context(), biz.AppCatalogSourceQuery{
		Page: pagination.PageOption{PageNumber: 1, ResultPerPage: 20},
	})
	require.NoError(t, err)
	require.Empty(t, page.Rows)
	require.Equal(t, url.Values{
		"sort_by":    {"created_at"},
		"sort_order": {"desc"},
		"page":       {"1"},
		"limit":      {"20"},
	}, received.URL.Query())
}

func TestDifyAppCatalogGetReadsTheBuiltInEnvironment(t *testing.T) {
	appID, workspaceID, versionID, publisherID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	catalog, received := newFakeDifyAppCatalog(t, http.StatusOK, `{
		"id": "`+appID.String()+`", "workspace_id": "`+workspaceID.String()+`", "workspace_name": null,
		"created_by": null, "name": "flow", "description": "", "mode": "advanced-chat",
		"icon_type": null, "icon": null, "icon_background": null,
		"created_at": 1767225600, "updated_at": 1767225600,
		"published_version": {
			"id": "`+versionID.String()+`", "version": "2026-01-02 00:00:00", "version_number": 4,
			"marked_name": "v4", "marked_comment": "ship it", "published_at": 1767312000,
			"created_by": {"id": "`+publisherID.String()+`", "name": "Grace", "email": "grace@example.com"}
		},
		"published_version_count": 6,
		"site": {"enabled": true, "code": "abc123", "app_base_url": "https://udify.app"},
		"api": {"enabled": false, "base_url": "https://api.dify.ai/v1", "api_key_count": 2},
		"mcp_server": null, "triggers": [],
		"invocation_count_24h": 9, "failed_invocation_count_24h": 3, "last_invoked_at": 1767398400
	}`)

	detail, err := catalog.Get(t.Context(), appID)
	require.NoError(t, err)
	require.Equal(t, "/inner/api/enterprise/apps/"+appID.String(), received.URL.Path)
	require.Equal(t, workspaceID, detail.WorkspaceID)
	require.Nil(t, detail.Creator)
	require.Equal(t, biz.AppCatalogBuiltInSummary{Published: true, Invocations: 9}, detail.BuiltIn)
	publishedAt := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	require.Equal(t, &biz.ConsoleWorkflowVersion{
		ID:            versionID,
		Version:       "2026-01-02 00:00:00",
		MarkedName:    "v4",
		MarkedComment: "ship it",
		VersionNumber: new(int32(4)),
		CreatedAt:     publishedAt,
		CreatedBy:     &biz.ConsoleWorkflowVersionCreator{ID: publisherID.String(), Name: "Grace", Email: "grace@example.com"},
	}, detail.Version)
	require.Equal(t, uint32(6), detail.VersionCount)
	require.Equal(t, &publishedAt, detail.PublishedAt)
	require.Equal(t, biz.AppCatalogAccess{WebAppEnabled: true, WebAppCode: "abc123"}, detail.Access)
	require.Equal(t, int64(3), detail.FailedInvocations)
	require.Equal(t, new(time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)), detail.LastInvokedAt)
}

func TestDifyAppCatalogGetReadsAnUnpublishedAppAsHavingNoBuiltIn(t *testing.T) {
	appID := uuid.New()
	catalog, _ := newFakeDifyAppCatalog(t, http.StatusOK, `{
		"id": "`+appID.String()+`", "workspace_id": "`+uuid.NewString()+`", "workspace_name": "ws",
		"created_by": null, "name": "flow", "description": "", "mode": "workflow",
		"icon_type": null, "icon": null, "icon_background": null,
		"created_at": 1767225600, "updated_at": 1767225600,
		"published_version": null, "published_version_count": 0,
		"site": {"enabled": false, "code": null, "app_base_url": null},
		"api": {"enabled": true, "base_url": null, "api_key_count": 0},
		"mcp_server": null, "triggers": [],
		"invocation_count_24h": 0, "failed_invocation_count_24h": 0, "last_invoked_at": null
	}`)

	detail, err := catalog.Get(t.Context(), appID)
	require.NoError(t, err)
	require.False(t, detail.BuiltIn.Published)
	require.Nil(t, detail.Version)
	require.Nil(t, detail.PublishedAt)
	require.Nil(t, detail.LastInvokedAt)
	require.Equal(t, biz.AppCatalogAccess{APIEnabled: true}, detail.Access)
}

func TestDifyAppCatalogReadsAppsWithNoPublishStepAsServedByBuiltIn(t *testing.T) {
	for _, mode := range []string{"chat", "completion", "agent-chat"} {
		t.Run(mode, func(t *testing.T) {
			appID := uuid.New()
			catalog, _ := newFakeDifyAppCatalog(t, http.StatusOK, `{
				"id": "`+appID.String()+`", "workspace_id": "`+uuid.NewString()+`", "workspace_name": "ws",
				"created_by": null, "name": "legacy", "description": "", "mode": "`+mode+`",
				"icon_type": null, "icon": null, "icon_background": null,
				"created_at": 1767225600, "updated_at": 1767225600,
				"published_version": null, "published_version_count": 0,
				"site": {"enabled": true, "code": "abc", "app_base_url": null},
				"api": {"enabled": true, "base_url": null, "api_key_count": 0},
				"mcp_server": null, "triggers": [],
				"invocation_count_24h": 4, "failed_invocation_count_24h": 1, "last_invoked_at": 1767398400
			}`)
			detail, err := catalog.Get(t.Context(), appID)
			require.NoError(t, err)
			require.Equal(t, biz.AppCatalogBuiltInSummary{Published: true, Invocations: 4}, detail.BuiltIn)
			require.Nil(t, detail.Version, "these modes keep no versions")

			catalog, _ = newFakeDifyAppCatalog(t, http.StatusOK, `{
				"data": [{
					"id": "`+appID.String()+`", "workspace_id": "`+uuid.NewString()+`", "workspace_name": "ws",
					"created_by": null, "name": "legacy", "description": "", "mode": "`+mode+`",
					"icon_type": null, "icon": null, "icon_background": null,
					"created_at": 1767225600, "updated_at": 1767225600,
					"published": false, "invocation_count_24h": 4
				}],
				"has_more": false, "limit": 20, "page": 1, "total": 1
			}`)
			page, err := catalog.List(t.Context(), biz.AppCatalogSourceQuery{Page: pagination.PageOption{PageNumber: 1, ResultPerPage: 20}})
			require.NoError(t, err)
			require.Equal(t, biz.AppCatalogBuiltInSummary{Published: true, Invocations: 4}, page.Rows[0].BuiltIn)
		})
	}

	catalog, _ := newFakeDifyAppCatalog(t, http.StatusOK, `{
		"data": [{
			"id": "`+uuid.NewString()+`", "workspace_id": "`+uuid.NewString()+`", "workspace_name": "ws",
			"created_by": null, "name": "agent", "description": "", "mode": "agent",
			"icon_type": null, "icon": null, "icon_background": null,
			"created_at": 1767225600, "updated_at": 1767225600,
			"published": false, "invocation_count_24h": 0
		}],
		"has_more": false, "limit": 20, "page": 1, "total": 1
	}`)
	page, err := catalog.List(t.Context(), biz.AppCatalogSourceQuery{Page: pagination.PageOption{PageNumber: 1, ResultPerPage: 20}})
	require.NoError(t, err)
	require.False(t, page.Rows[0].BuiltIn.Published, "an Agent v2 app does publish, so unpublished still means unserved")
}

func TestDifyAppCatalogGetReadsAnActiveMCPServer(t *testing.T) {
	appID := uuid.New()
	body := func(mcpStatus string) string {
		return `{
		"id": "` + appID.String() + `", "workspace_id": "` + uuid.NewString() + `", "workspace_name": "ws",
		"created_by": null, "name": "flow", "description": "", "mode": "workflow",
		"icon_type": null, "icon": null, "icon_background": null,
		"created_at": 1767225600, "updated_at": 1767225600,
		"published_version": null, "published_version_count": 0,
		"site": {"enabled": false, "code": null, "app_base_url": null},
		"api": {"enabled": false, "base_url": null, "api_key_count": 0},
		"mcp_server": {"server_code": "secret-code", "status": "` + mcpStatus + `"},
		"triggers": [],
		"invocation_count_24h": 0, "failed_invocation_count_24h": 0, "last_invoked_at": null
	}`
	}

	catalog, _ := newFakeDifyAppCatalog(t, http.StatusOK, body("active"))
	detail, err := catalog.Get(t.Context(), appID)
	require.NoError(t, err)
	require.True(t, detail.Access.MCPEnabled)

	catalog, _ = newFakeDifyAppCatalog(t, http.StatusOK, body("inactive"))
	detail, err = catalog.Get(t.Context(), appID)
	require.NoError(t, err)
	require.False(t, detail.Access.MCPEnabled, "a server Studio switched off accepts no calls")
}

func TestDifyAppCatalogGetReadsATriggerStartedWorkflowWithoutSiteOrAPI(t *testing.T) {
	appID := uuid.New()
	catalog, _ := newFakeDifyAppCatalog(t, http.StatusOK, `{
		"id": "`+appID.String()+`", "workspace_id": "`+uuid.NewString()+`", "workspace_name": "ws",
		"created_by": null, "name": "flow", "description": "", "mode": "workflow",
		"icon_type": null, "icon": null, "icon_background": null,
		"created_at": 1767225600, "updated_at": 1767225600,
		"published_version": null, "published_version_count": 0,
		"site": null, "api": null, "mcp_server": null,
		"triggers": [
			{"id": "t1", "node_id": "n1", "trigger_type": "trigger-webhook", "title": "Inbound", "provider_name": null,
			 "status": "enabled", "webhook_url": "https://api.example.com/triggers/webhook/secret"},
			{"id": "t2", "node_id": "n2", "trigger_type": "trigger-plugin", "title": "Mentioned", "provider_name": "slack",
			 "status": "unauthorized", "webhook_url": null}
		],
		"invocation_count_24h": 0, "failed_invocation_count_24h": 0, "last_invoked_at": null
	}`)

	detail, err := catalog.Get(t.Context(), appID)
	require.NoError(t, err)
	require.Equal(t, biz.AppCatalogAccess{
		Triggers: []biz.AppCatalogTrigger{
			{Type: "trigger-webhook", Title: "Inbound", Status: "enabled"},
			{Type: "trigger-plugin", Title: "Mentioned", ProviderName: "slack", Status: "unauthorized"},
		},
	}, detail.Access, "webhook URLs are credentials and are never read")
}

func TestDifyAppCatalogGetMapsAMissingAppToNotFound(t *testing.T) {
	catalog, _ := newFakeDifyAppCatalog(t, http.StatusNotFound, `{"code": "not_found", "message": "App not found", "status": 404}`)

	_, err := catalog.Get(t.Context(), uuid.New())
	require.ErrorIs(t, err, biz.ErrAppNotFound)
}

func TestDifyAppCatalogGetSurfacesOtherFailures(t *testing.T) {
	catalog, _ := newFakeDifyAppCatalog(t, http.StatusInternalServerError, `{"code": "internal", "message": "boom", "status": 500}`)

	_, err := catalog.Get(t.Context(), uuid.New())
	require.Error(t, err)
	require.NotErrorIs(t, err, biz.ErrAppNotFound)
}
