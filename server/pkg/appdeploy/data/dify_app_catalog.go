package data

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/apiv1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	difyutils "github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
	"github.com/langgenius/dify-enterprise/pkg/util/ptr"
)

type difyAppCatalog struct {
	apps apiv1.Apps
}

func NewDifyAppCatalog(dify difyclient.DifyInterface) biz.AppCatalogSource {
	return &difyAppCatalog{apps: dify.APIV1().Apps()}
}

func (c *difyAppCatalog) List(ctx context.Context, query biz.AppCatalogSourceQuery) (biz.AppCatalogSourcePage, error) {
	page, err := c.apps.List(ctx, difyAppListParams(query))
	if err != nil {
		return biz.AppCatalogSourcePage{}, fmt.Errorf("dify list apps: %w", err)
	}
	rows := make([]*biz.AppCatalogRow, 0, len(page.Data))
	for _, item := range page.Data {
		row, err := difyAppCatalogRow(appSummary{
			id: item.Id, workspaceID: item.WorkspaceId, workspaceName: item.WorkspaceName, creator: item.CreatedBy,
			name: item.Name, mode: item.Mode, iconType: item.IconType, icon: item.Icon,
			iconBackground: item.IconBackground, createdAt: item.CreatedAt,
		})
		if err != nil {
			return biz.AppCatalogSourcePage{}, err
		}
		row.BuiltIn = biz.AppCatalogBuiltInSummary{
			Published:   difyServedByBuiltIn(item.Mode, item.Published),
			Invocations: int64(item.InvocationCount24h),
		}
		rows = append(rows, row)
	}
	return biz.AppCatalogSourcePage{Rows: rows, Total: int32(page.Total)}, nil
}

func (c *difyAppCatalog) Get(ctx context.Context, appID uuid.UUID) (*biz.AppCatalogSourceDetail, error) {
	detail, err := c.apps.Get(ctx, appID)
	if httpErr, ok := errors.AsType[*difyutils.HTTPError](err); ok && httpErr.StatusCode == http.StatusNotFound {
		return nil, biz.ErrAppNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("dify get app: %w", err)
	}
	row, err := difyAppCatalogRow(appSummary{
		id: detail.Id, workspaceID: detail.WorkspaceId, workspaceName: detail.WorkspaceName, creator: detail.CreatedBy,
		name: detail.Name, mode: detail.Mode, iconType: detail.IconType, icon: detail.Icon,
		iconBackground: detail.IconBackground, createdAt: detail.CreatedAt,
	})
	if err != nil {
		return nil, err
	}
	builtIn := detail
	row.BuiltIn = biz.AppCatalogBuiltInSummary{
		Published:   difyServedByBuiltIn(detail.Mode, builtIn.PublishedVersion != nil),
		Invocations: int64(builtIn.InvocationCount24h),
	}
	out := &biz.AppCatalogSourceDetail{
		AppCatalogRow:     row,
		VersionCount:      uint32(max(builtIn.PublishedVersionCount, 0)),
		FailedInvocations: int64(builtIn.FailedInvocationCount24h),
		Access: biz.AppCatalogAccess{
			MCPEnabled: builtIn.McpServer != nil && builtIn.McpServer.Status == difyMCPServerActive,
			Triggers:   difyTriggers(builtIn.Triggers),
		},
	}
	// Dify reports no site or API for a workflow started by triggers: neither can run it.
	if site := builtIn.Site; site != nil {
		out.Access.WebAppEnabled = site.Enabled
		out.Access.WebAppCode = ptr.Deref(site.Code)
	}
	if api := builtIn.Api; api != nil {
		out.Access.APIEnabled = api.Enabled
	}
	if builtIn.LastInvokedAt != nil {
		out.LastInvokedAt = new(difyTime(*builtIn.LastInvokedAt))
	}
	if published := builtIn.PublishedVersion; published != nil {
		if out.Version, err = difyPublishedVersion(published); err != nil {
			return nil, err
		}
		out.PublishedAt = new(difyTime(published.PublishedAt))
	}
	return out, nil
}

// Dify's published means "has a published version", which chat, completion and
// agent-chat apps never have: they have no publish step, and the built-in
// environment serves them from the moment they exist.
func difyServedByBuiltIn(mode string, published bool) bool {
	switch mode {
	case "chat", "completion", "agent-chat":
		return true
	default:
		return published
	}
}

// Dify's AppMCPServerStatus: a server that exists but is "inactive" accepts no calls.
const difyMCPServerActive = "active"

func difyTriggers(triggers []gen.EnterpriseAppTriggerResponse) []biz.AppCatalogTrigger {
	var out []biz.AppCatalogTrigger
	for _, trigger := range triggers {
		out = append(out, biz.AppCatalogTrigger{
			Type:         trigger.TriggerType,
			Title:        trigger.Title,
			ProviderName: ptr.Deref(trigger.ProviderName),
			Status:       trigger.Status,
		})
	}
	return out
}

func difyAppListParams(query biz.AppCatalogSourceQuery) *gen.EnterpriseAppListParams {
	sortBy := gen.CreatedAt
	if query.SortBy == biz.AppCatalogSortByName {
		sortBy = gen.Name
	}
	sortOrder := gen.Desc
	if query.SortOrder == biz.AppCatalogSortOrderAscending {
		sortOrder = gen.Asc
	}
	params := &gen.EnterpriseAppListParams{
		Page:      new(int(query.Page.PageNumber)),
		Limit:     new(int(query.Page.ResultPerPage)),
		SortBy:    &sortBy,
		SortOrder: &sortOrder,
	}
	if query.Search != "" {
		params.Name = &query.Search
	}
	if len(query.Modes) > 0 {
		modes := make([]gen.EnterpriseAppListParamsModes, 0, len(query.Modes))
		for _, mode := range query.Modes {
			modes = append(modes, gen.EnterpriseAppListParamsModes(mode))
		}
		params.Modes = &modes
	}
	if len(query.WorkspaceIDs) > 0 {
		params.WorkspaceIds = &query.WorkspaceIDs
	}
	return params
}

// The list item and the detail carry the same app fields under different types.
type appSummary struct {
	id, workspaceID, name, mode    string
	workspaceName                  *string
	creator                        *gen.EnterpriseAppCreatorResponse
	iconType, icon, iconBackground *string
	createdAt                      int
}

func difyAppCatalogRow(app appSummary) (*biz.AppCatalogRow, error) {
	id, err := uuid.Parse(app.id)
	if err != nil {
		return nil, fmt.Errorf("dify returned invalid app id %q: %w", app.id, err)
	}
	workspaceID, err := uuid.Parse(app.workspaceID)
	if err != nil {
		return nil, fmt.Errorf("dify returned invalid workspace id %q for app %s: %w", app.workspaceID, id, err)
	}
	row := &biz.AppCatalogRow{
		ID:             id,
		WorkspaceID:    workspaceID,
		WorkspaceName:  ptr.Deref(app.workspaceName),
		Name:           app.name,
		Mode:           app.mode,
		IconType:       ptr.Deref(app.iconType),
		Icon:           ptr.Deref(app.icon),
		IconBackground: ptr.Deref(app.iconBackground),
		CreatedAt:      difyTime(app.createdAt),
	}
	if app.creator != nil {
		if creatorID, err := uuid.Parse(app.creator.Id); err == nil {
			row.Creator = &biz.AppCatalogCreator{ID: creatorID, Name: app.creator.Name, Email: app.creator.Email}
		}
	}
	return row, nil
}

func difyPublishedVersion(published *gen.EnterpriseAppPublishedVersionResponse) (*biz.ConsoleWorkflowVersion, error) {
	id, err := uuid.Parse(published.Id)
	if err != nil {
		return nil, fmt.Errorf("dify returned invalid published version id %q: %w", published.Id, err)
	}
	version := &biz.ConsoleWorkflowVersion{
		ID:            id,
		Version:       ptr.Deref(published.Version),
		MarkedName:    ptr.Deref(published.MarkedName),
		MarkedComment: ptr.Deref(published.MarkedComment),
		CreatedAt:     difyTime(published.PublishedAt),
	}
	if published.VersionNumber != nil {
		version.VersionNumber = new(int32(*published.VersionNumber))
	}
	if creator := published.CreatedBy; creator != nil {
		version.CreatedBy = &biz.ConsoleWorkflowVersionCreator{ID: creator.Id, Name: creator.Name, Email: creator.Email}
	}
	return version, nil
}

// Dify's inner API reports times as Unix seconds.
func difyTime(seconds int) time.Time {
	return time.Unix(int64(seconds), 0).UTC()
}
