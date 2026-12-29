package service

import (
	"context"
	"log/slog"
	"sort"
	"time"

	"google.golang.org/protobuf/types/known/emptypb"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/membership"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/stats"
)

type ResourceGroupService struct {
	v1.UnimplementedResourceGroupServiceServer
	groupUsecase      group.CommonUsecase
	membershipUsecase membership.CommonUsecase
	statsUsecase      stats.Usecase
	logger            *slog.Logger
}

func NewResourceGroupService(
	groupUsecase group.CommonUsecase,
	membershipUsecase membership.CommonUsecase,
	statsUsecase stats.Usecase,
	logger *slog.Logger,
) *ResourceGroupService {
	if logger == nil {
		logger = slog.Default()
	}
	return &ResourceGroupService{
		groupUsecase:      groupUsecase,
		membershipUsecase: membershipUsecase,
		statsUsecase:      statsUsecase,
		logger:            logger,
	}
}

func (s *ResourceGroupService) ListResourceGroups(ctx context.Context, req *v1.ListResourceGroupsRequest) (*v1.ListResourceGroupsResponse, error) {
	opt := group.ListOption{}
	if search := req.GetSearch(); search != "" {
		opt.Selector = &group.Selector{Name: search}
	}
	groups, _, err := s.groupUsecase.List(ctx, opt)
	if err != nil {
		return nil, err
	}
	summaries, err := s.statsUsecase.ListStats(ctx, groups)
	if err != nil {
		s.logger.Warn("failed to load group stats", "error", err)
		summaries = map[string]*stats.GroupSummary{}
	}
	sortGroupsByMetric(groups, summaries, req.GetSortBy(), req.GetSortOrder())
	items := make([]*v1.ResourceGroupItem, len(groups))
	for i, g := range groups {
		sum := summaries[g.ID]
		if sum == nil {
			sum = &stats.GroupSummary{}
		}
		items[i] = toResourceGroupItem(g, sum)
	}
	return &v1.ListResourceGroupsResponse{Items: items, Total: int64(len(items))}, nil
}

func sortGroupsByMetric(groups []*rg.ResourceGroup, summaries map[string]*stats.GroupSummary, sortBy v1.SortField, order v1.SortOrder) {
	var key func(g *rg.ResourceGroup) int64
	switch sortBy {
	case v1.SortField_SORT_FIELD_TOKEN_USAGE:
		key = func(g *rg.ResourceGroup) int64 { return summaryOf(summaries, g.ID).TokenUsage }
	case v1.SortField_SORT_FIELD_RPM:
		key = func(g *rg.ResourceGroup) int64 { return int64(summaryOf(summaries, g.ID).RPMStatus) }
	case v1.SortField_SORT_FIELD_CONCURRENCY:
		key = func(g *rg.ResourceGroup) int64 { return int64(summaryOf(summaries, g.ID).ConcStatus) }
	default:
		return
	}
	sortByKey(groups, key, order)
}

func sortAppStatsByMetric(apps []*stats.AppStat, sortBy v1.SortField, order v1.SortOrder) {
	var key func(a *stats.AppStat) int64
	switch sortBy {
	case v1.SortField_SORT_FIELD_TOKEN_USAGE:
		key = func(a *stats.AppStat) int64 { return a.TokenUsage }
	case v1.SortField_SORT_FIELD_RPM:
		key = func(a *stats.AppStat) int64 { return a.RPM }
	case v1.SortField_SORT_FIELD_CONCURRENCY:
		key = func(a *stats.AppStat) int64 { return a.Concurrency }
	default:
		return
	}
	sortByKey(apps, key, order)
}

func sortByKey[T any](items []T, key func(T) int64, order v1.SortOrder) {
	asc := order == v1.SortOrder_SORT_ORDER_ASC
	sort.SliceStable(items, func(i, j int) bool {
		a, b := key(items[i]), key(items[j])
		if asc {
			return a < b
		}
		return a > b
	})
}

var zeroGroupSummary = &stats.GroupSummary{}

func summaryOf(summaries map[string]*stats.GroupSummary, id string) *stats.GroupSummary {
	if sum := summaries[id]; sum != nil {
		return sum
	}
	return zeroGroupSummary
}

func (s *ResourceGroupService) CreateResourceGroup(ctx context.Context, req *v1.CreateResourceGroupRequest) (*v1.ResourceGroupDetail, error) {
	created, err := s.groupUsecase.Create(ctx, &rg.ResourceGroup{
		Name:        req.GetName(),
		Description: req.GetDescription(),
	})
	if err != nil {
		return nil, err
	}
	return toResourceGroupDetail(created), nil
}

func (s *ResourceGroupService) GetResourceGroup(ctx context.Context, req *v1.GetResourceGroupRequest) (*v1.ResourceGroupDetail, error) {
	g, err := s.groupUsecase.Get(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	return toResourceGroupDetail(g), nil
}

func (s *ResourceGroupService) UpdateResourceGroup(ctx context.Context, req *v1.UpdateResourceGroupRequest) (*v1.ResourceGroupDetail, error) {
	updated, err := s.groupUsecase.Update(ctx, &rg.ResourceGroup{
		ID:                req.GetId(),
		Name:              req.GetName(),
		Description:       req.GetDescription(),
		Enabled:           req.GetEnabled(),
		RPMLimit:          req.GetRpmLimit(),
		RPMAction:         req.GetRpmAction(),
		ConcurrencyLimit:  req.GetConcurrencyLimit(),
		ConcurrencyAction: req.GetConcurrencyAction(),
		TokenQuota:        req.GetTokenQuota(),
		TokenAction:       req.GetTokenAction(),
	})
	if err != nil {
		return nil, err
	}
	return toResourceGroupDetail(updated), nil
}

func (s *ResourceGroupService) DeleteResourceGroup(ctx context.Context, req *v1.DeleteResourceGroupRequest) (*emptypb.Empty, error) {
	if err := s.groupUsecase.Delete(ctx, req.GetId()); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *ResourceGroupService) ListGroupApps(ctx context.Context, req *v1.ListGroupAppsRequest) (*v1.ListGroupAppsResponse, error) {
	wsFilter := req.GetWorkspaceName()
	search := req.GetSearch()
	var sel *membership.Selector
	if wsFilter != "" || search != "" {
		sel = &membership.Selector{WorkspaceName: wsFilter, NameQuery: search}
	}
	appStats, err := s.statsUsecase.AppStats(ctx, req.GetId(), sel)
	if err != nil {
		return nil, err
	}
	sortAppStatsByMetric(appStats, req.GetSortBy(), req.GetSortOrder())
	page, limit := normPage(req.GetPage(), req.GetLimit())
	total := int64(len(appStats))
	start, end := pagination.SliceWindow(page, limit, total)
	items := make([]*v1.GroupAppItem, 0, end-start)
	for _, a := range appStats[start:end] {
		items = append(items, &v1.GroupAppItem{
			AppId:         a.AppID,
			AppName:       a.AppName,
			WorkspaceId:   a.WorkspaceID,
			WorkspaceName: a.WorkspaceName,
			AppStatus:     a.AppStatus,
			TokenUsage:    a.TokenUsage,
			Rpm:           a.RPM,
			Concurrency:   a.Concurrency,
		})
	}
	return &v1.ListGroupAppsResponse{Items: items, Total: total}, nil
}

func (s *ResourceGroupService) AddGroupApps(ctx context.Context, req *v1.AddGroupAppsRequest) (*emptypb.Empty, error) {
	if err := s.membershipUsecase.AddApps(ctx, req.GetId(), req.GetAppIds()); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *ResourceGroupService) RemoveGroupApp(ctx context.Context, req *v1.RemoveGroupAppRequest) (*emptypb.Empty, error) {
	if err := s.membershipUsecase.RemoveApp(ctx, req.GetId(), req.GetAppId()); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *ResourceGroupService) SearchApps(ctx context.Context, req *v1.SearchAppsRequest) (*v1.SearchAppsResponse, error) {
	page, limit := normPage(req.GetPage(), req.GetLimit())
	apps, total, err := s.membershipUsecase.SearchAvailableApps(ctx, req.GetId(), req.GetQ(), req.GetWorkspaceName(), page, limit)
	if err != nil {
		return nil, err
	}
	items := make([]*v1.SearchAppItem, len(apps))
	for i, a := range apps {
		items[i] = &v1.SearchAppItem{
			AppId:          a.AppID,
			AppName:        a.AppName,
			WorkspaceId:    a.WorkspaceID,
			WorkspaceName:  a.WorkspaceName,
			AppStatus:      a.AppStatus,
			Icon:           a.Icon,
			IconType:       a.IconType,
			IconBackground: a.IconBackground,
			CreatedByName:  a.CreatedByName,
		}
	}
	return &v1.SearchAppsResponse{Items: items, Total: total}, nil
}

func toResourceGroupItem(g *rg.ResourceGroup, sum *stats.GroupSummary) *v1.ResourceGroupItem {
	return &v1.ResourceGroupItem{
		Id:               g.ID,
		Name:             g.Name,
		Description:      g.Description,
		Enabled:          g.Enabled,
		RpmLimit:         g.RPMLimit,
		ConcurrencyLimit: g.ConcurrencyLimit,
		TokenQuota:       g.TokenQuota,
		TokenUsage:       sum.TokenUsage,
		AppCount:         sum.AppCount,
		RpmStatus:        sum.RPMStatus,
		ConcStatus:       sum.ConcStatus,
		CreatedAt:        g.CreatedAt.Format(time.RFC3339),
		UpdatedAt:        g.UpdatedAt.Format(time.RFC3339),
	}
}

func toResourceGroupDetail(g *rg.ResourceGroup) *v1.ResourceGroupDetail {
	return &v1.ResourceGroupDetail{
		Id:                g.ID,
		Name:              g.Name,
		Description:       g.Description,
		Enabled:           g.Enabled,
		RpmLimit:          g.RPMLimit,
		RpmAction:         g.RPMAction,
		ConcurrencyLimit:  g.ConcurrencyLimit,
		ConcurrencyAction: g.ConcurrencyAction,
		TokenQuota:        g.TokenQuota,
		TokenAction:       g.TokenAction,
		CreatedAt:         g.CreatedAt.Format(time.RFC3339),
		UpdatedAt:         g.UpdatedAt.Format(time.RFC3339),
	}
}

func normPage(page, limit int32) (int32, int32) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 20
	} else if limit > 50 {
		limit = 50
	}
	return page, limit
}
