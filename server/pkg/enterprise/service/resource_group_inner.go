package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/app"
	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/enforcement"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/membership"
	rgruntime "github.com/langgenius/dify-enterprise/pkg/resource-group/runtime"
	goredis "github.com/redis/go-redis/v9"
)

var _ v1.ResourceGroupInnerHTTPServer = (*ResourceGroupInnerService)(nil)

const appIdentityResolveCacheTTL = 10 * time.Minute

type ResourceGroupInnerService struct {
	v1.UnimplementedResourceGroupInnerServer
	appRepo       app.AppRepo
	groupResolver appGroupResolver
	tracker       runtimeAdmissionTracker
	redisClient   goredis.UniversalClient
	logger        *slog.Logger
}

type appGroupResolver interface {
	Resolve(ctx context.Context, appID string) (*enforcement.ResolveResult, error)
}

type runtimeAdmissionTracker interface {
	AdmitRequest(ctx context.Context, appID string, groups []enforcement.ResolvedGroup) (*rgruntime.Decision, error)
	ReleaseRequest(ctx context.Context, admission *rgruntime.Admission) error
}

func NewResourceGroupInnerService(groupRepo group.Repo, membershipRepo membership.Repo, appRepo app.AppRepo, tracker *rgruntime.Tracker, redisClient goredis.UniversalClient, logger *slog.Logger) *ResourceGroupInnerService {
	return &ResourceGroupInnerService{
		appRepo:       appRepo,
		groupResolver: newEnterpriseGroupResolver(groupRepo, membershipRepo, redisClient, logger),
		tracker:       tracker,
		redisClient:   redisClient,
		logger:        logger,
	}
}

type cachedMembership struct {
	MembershipID string `json:"membership_id"`
	GroupID      string `json:"group_id"`
}

type cachedGroupState struct {
	ID      string              `json:"id"`
	Enabled bool                `json:"enabled,omitempty"`
	Limits  []enforcement.Limit `json:"limits,omitempty"`
}

type enterpriseGroupResolver struct {
	groupRepo      group.Repo
	membershipRepo membership.Repo
	redis          goredis.UniversalClient
	ttl            time.Duration
	logger         *slog.Logger
}

func newEnterpriseGroupResolver(groupRepo group.Repo, membershipRepo membership.Repo, redisClient goredis.UniversalClient, logger *slog.Logger) *enterpriseGroupResolver {
	if logger == nil {
		logger = slog.Default()
	}
	return &enterpriseGroupResolver{
		groupRepo:      groupRepo,
		membershipRepo: membershipRepo,
		redis:          redisClient,
		ttl:            time.Minute,
		logger:         logger,
	}
}

func (r *enterpriseGroupResolver) Resolve(ctx context.Context, appID string) (*enforcement.ResolveResult, error) {
	if appID == "" {
		return &enforcement.ResolveResult{Groups: nil}, nil
	}
	memberships, err := r.loadMemberships(ctx, appID)
	if err != nil {
		return nil, fmt.Errorf("load app memberships: %w", err)
	}
	if len(memberships) == 0 {
		return &enforcement.ResolveResult{Groups: nil}, nil
	}
	groupIDs := uniqueGroupIDs(memberships)
	states, missingGroupIDs, err := r.loadGroupStates(ctx, groupIDs)
	if err != nil {
		return nil, fmt.Errorf("load group states: %w", err)
	}
	if len(missingGroupIDs) > 0 {
		r.invalidateMembershipCache(ctx, appID)
	}
	groups := make([]enforcement.ResolvedGroup, 0, len(memberships))
	for _, membership := range memberships {
		state := states[membership.GroupID]
		if state == nil {
			continue
		}
		if !state.Enabled {
			continue
		}
		groups = append(groups, state.toResolvedGroup(membership.MembershipID))
	}
	return &enforcement.ResolveResult{Groups: groups}, nil
}

func (r *enterpriseGroupResolver) loadMemberships(ctx context.Context, appID string) ([]cachedMembership, error) {
	if r.redis != nil {
		if data, err := r.redis.Get(ctx, enforcement.ResolveMembershipCacheKey(appID)).Bytes(); err == nil {
			var memberships []cachedMembership
			if err := json.Unmarshal(data, &memberships); err == nil {
				return memberships, nil
			} else {
				r.logger.Warn("failed to unmarshal cached resolve memberships, falling through to DB", "app_id", appID, "error", err)
			}
		}
	}
	memberships, err := r.fetchMemberships(ctx, appID)
	if err != nil {
		return nil, err
	}
	r.cacheValue(ctx, enforcement.ResolveMembershipCacheKey(appID), memberships, "resolve memberships", "app_id", appID)
	return memberships, nil
}

func (r *enterpriseGroupResolver) fetchMemberships(ctx context.Context, appID string) ([]cachedMembership, error) {
	apps, err := r.membershipRepo.ListByAppIDRaw(ctx, appID)
	if err != nil {
		return nil, err
	}
	memberships := make([]cachedMembership, 0, len(apps))
	for _, app := range apps {
		memberships = append(memberships, cachedMembership{MembershipID: app.ID, GroupID: app.ResourceGroupID})
	}
	return memberships, nil
}

func (r *enterpriseGroupResolver) loadGroupStates(ctx context.Context, groupIDs []string) (map[string]*cachedGroupState, map[string]struct{}, error) {
	states := make(map[string]*cachedGroupState, len(groupIDs))
	missing := make(map[string]struct{})
	if len(groupIDs) == 0 {
		return states, missing, nil
	}
	missingGroupIDs := groupIDs
	if r.redis != nil {
		keys := make([]string, 0, len(groupIDs))
		for _, groupID := range groupIDs {
			keys = append(keys, enforcement.ResolveGroupStateCacheKey(groupID))
		}
		results, err := r.redis.MGet(ctx, keys...).Result()
		if err != nil {
			r.logger.Warn("failed to read cached resolve group states, falling through to DB", "group_ids", groupIDs, "error", err)
		} else {
			cacheMissIDs := make([]string, 0, len(groupIDs))
			for idx, result := range results {
				groupID := groupIDs[idx]
				if state, ok := decodeCachedGroupState(result); ok {
					states[groupID] = state
					continue
				}
				cacheMissIDs = append(cacheMissIDs, groupID)
			}
			missingGroupIDs = cacheMissIDs
		}
	}
	if len(missingGroupIDs) == 0 {
		return states, missing, nil
	}
	fetched, err := r.groupRepo.GetByIDs(ctx, missingGroupIDs)
	if err != nil {
		return nil, nil, err
	}
	fetchedByID := make(map[string]*cachedGroupState, len(fetched))
	for _, g := range fetched {
		if g == nil {
			continue
		}
		fetchedByID[g.ID] = &cachedGroupState{
			ID:      g.ID,
			Enabled: g.Enabled,
			Limits:  buildResolvedLimits(g),
		}
	}
	toCache := make(map[string]*cachedGroupState, len(fetchedByID))
	for _, groupID := range missingGroupIDs {
		state, ok := fetchedByID[groupID]
		if !ok {
			missing[groupID] = struct{}{}
			continue
		}
		states[groupID] = state
		toCache[groupID] = state
	}
	r.cacheGroupStates(ctx, toCache)
	return states, missing, nil
}

func (r *enterpriseGroupResolver) cacheGroupStates(ctx context.Context, states map[string]*cachedGroupState) {
	if r.redis == nil || len(states) == 0 {
		return
	}
	pipe := r.redis.Pipeline()
	for groupID, state := range states {
		encoded, err := json.Marshal(state)
		if err != nil {
			r.logger.Warn("failed to marshal cached resolve group state", "group_id", groupID, "error", err)
			continue
		}
		pipe.Set(ctx, enforcement.ResolveGroupStateCacheKey(groupID), encoded, r.ttl)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		r.logger.Warn("failed to cache resolve group states", "error", err)
	}
}

func (r *enterpriseGroupResolver) invalidateMembershipCache(ctx context.Context, appID string) {
	if r.redis == nil || appID == "" {
		return
	}
	if err := r.redis.Del(ctx, enforcement.ResolveMembershipCacheKey(appID)).Err(); err != nil {
		r.logger.Warn("failed to invalidate stale resolve memberships", "app_id", appID, "error", err)
	}
}

func (r *enterpriseGroupResolver) cacheValue(ctx context.Context, key string, value any, kind string, field string, id string) {
	if r.redis == nil {
		return
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		r.logger.Warn("failed to marshal cached "+kind, field, id, "error", err)
		return
	}
	if err := r.redis.Set(ctx, key, encoded, r.ttl).Err(); err != nil {
		r.logger.Warn("failed to cache "+kind, field, id, "error", err)
	}
}

func decodeCachedGroupState(value any) (*cachedGroupState, bool) {
	if value == nil {
		return nil, false
	}
	var data []byte
	switch v := value.(type) {
	case string:
		data = []byte(v)
	case []byte:
		data = v
	default:
		return nil, false
	}
	var state cachedGroupState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, false
	}
	return &state, true
}

func uniqueGroupIDs(memberships []cachedMembership) []string {
	groupIDs := make([]string, 0, len(memberships))
	seen := make(map[string]struct{}, len(memberships))
	for _, membership := range memberships {
		if membership.GroupID == "" {
			continue
		}
		if _, ok := seen[membership.GroupID]; ok {
			continue
		}
		seen[membership.GroupID] = struct{}{}
		groupIDs = append(groupIDs, membership.GroupID)
	}
	return groupIDs
}

func (s *cachedGroupState) toResolvedGroup(membershipID string) enforcement.ResolvedGroup {
	return enforcement.ResolvedGroup{
		MembershipID: membershipID,
		ID:           s.ID,
		Limits:       append([]enforcement.Limit(nil), s.Limits...),
	}
}

func toInnerGroupConfigs(resolvedGroups []enforcement.ResolvedGroup) []*v1.InnerGroupConfig {
	groups := make([]*v1.InnerGroupConfig, 0, len(resolvedGroups))
	for _, g := range resolvedGroups {
		limits := make([]*v1.LimitConfig, 0, len(g.Limits))
		for _, limit := range g.Limits {
			limits = append(limits, &v1.LimitConfig{
				Type:      limit.Type,
				Threshold: limit.Threshold,
				Action:    limit.Action,
				Reached:   limit.Reached,
			})
		}
		groups = append(groups, &v1.InnerGroupConfig{
			Id:           g.ID,
			Enabled:      true,
			MembershipId: g.MembershipID,
			Limits:       limits,
		})
	}
	return groups
}

func (s *ResourceGroupInnerService) InnerResolve(ctx context.Context, req *v1.InnerResolveRequest) (*v1.InnerResolveResponse, error) {
	appID, err := s.resolveIdentity(ctx, req)
	if err != nil {
		return nil, err
	}
	if appID == "" {
		return &v1.InnerResolveResponse{}, nil
	}
	resolved, err := s.groupResolver.Resolve(ctx, appID)
	if err != nil {
		return nil, err
	}
	response := &v1.InnerResolveResponse{AppId: appID, Groups: toInnerGroupConfigs(resolved.Groups)}
	decision, err := s.tracker.AdmitRequest(ctx, appID, dedupeAdmissionGroups(resolved.Groups))
	if err != nil {
		return nil, err
	}
	if decision == nil {
		return response, nil
	}
	response.Blocked = decision.Blocked
	response.BlockGroupId = decision.BlockGroupID
	response.BlockReason = decision.BlockReason
	if decision.Admission != nil && decision.Admission.Marker != "" {
		response.Admission = &v1.InnerAdmission{Marker: decision.Admission.Marker, ConcurrencyGroupIds: decision.Admission.ConcurrencyGroupIDs}
	}
	return response, nil
}

func (s *ResourceGroupInnerService) InnerReleaseAdmission(ctx context.Context, req *v1.InnerReleaseAdmissionRequest) (*v1.InnerReleaseAdmissionResponse, error) {
	admission := req.GetAdmission()
	if admission == nil || admission.GetMarker() == "" || len(admission.GetConcurrencyGroupIds()) == 0 {
		return &v1.InnerReleaseAdmissionResponse{}, nil
	}
	if err := s.tracker.ReleaseRequest(ctx, &rgruntime.Admission{Marker: admission.GetMarker(), ConcurrencyGroupIDs: admission.GetConcurrencyGroupIds()}); err != nil {
		return nil, err
	}
	return &v1.InnerReleaseAdmissionResponse{}, nil
}

func buildResolvedLimits(g *rg.ResourceGroup) []enforcement.Limit {
	limits := make([]enforcement.Limit, 0, 3)
	if g.RPMLimit > 0 {
		limits = append(limits, enforcement.Limit{
			Type:      v1.LimitType_LIMIT_TYPE_RPM,
			Threshold: int64(g.RPMLimit),
			Action:    g.RPMAction,
			Reached:   g.RPMLimitReachedAt != nil,
		})
	}
	if g.ConcurrencyLimit > 0 {
		limits = append(limits, enforcement.Limit{
			Type:      v1.LimitType_LIMIT_TYPE_CONCURRENCY,
			Threshold: int64(g.ConcurrencyLimit),
			Action:    g.ConcurrencyAction,
			Reached:   g.ConcurrencyLimitReachedAt != nil,
		})
	}
	if g.TokenQuota > 0 {
		limits = append(limits, enforcement.Limit{
			Type:      v1.LimitType_LIMIT_TYPE_TOKEN,
			Threshold: g.TokenQuota,
			Action:    g.TokenAction,
			Reached:   g.TokenLimitReachedAt != nil,
		})
	}
	return limits
}

func dedupeAdmissionGroups(groups []enforcement.ResolvedGroup) []enforcement.ResolvedGroup {
	deduped := make([]enforcement.ResolvedGroup, 0, len(groups))
	seen := make(map[string]struct{}, len(groups))
	for _, group := range groups {
		if group.ID == "" {
			continue
		}
		if _, ok := seen[group.ID]; ok {
			continue
		}
		seen[group.ID] = struct{}{}
		group.MembershipID = ""
		deduped = append(deduped, group)
	}
	return deduped
}

func (s *ResourceGroupInnerService) resolveAppIdentityWithCache(ctx context.Context, key string, fetch func() (string, error)) (string, error) {
	if s.redisClient != nil {
		if appID, err := s.redisClient.Get(ctx, key).Result(); err == nil && appID != "" {
			return appID, nil
		}
	}

	appID, err := fetch()
	if err != nil {
		return "", err
	}
	if appID == "" || s.redisClient == nil {
		return appID, nil
	}
	if err := s.redisClient.Set(ctx, key, appID, appIdentityResolveCacheTTL).Err(); err != nil && s.logger != nil {
		s.logger.Warn("failed to cache app identity", "key", key, "error", err)
	}
	return appID, nil
}

func (s *ResourceGroupInnerService) resolveIdentity(ctx context.Context, req *v1.InnerResolveRequest) (string, error) {
	switch identity := req.GetIdentity().(type) {
	case *v1.InnerResolveRequest_AppId:
		return identity.AppId, nil
	case *v1.InnerResolveRequest_Token:
		if identity.Token == "" {
			return "", nil
		}
		return s.resolveAppIdentityWithCache(ctx, rg.APITokenKeyPrefix+identity.Token, func() (string, error) {
			return s.appRepo.GetAppIDByToken(ctx, identity.Token)
		})
	case *v1.InnerResolveRequest_AppCode:
		if identity.AppCode == "" {
			return "", nil
		}
		return s.resolveAppIdentityWithCache(ctx, rg.AppCodeKeyPrefix+identity.AppCode, func() (string, error) {
			return s.appRepo.LookupAppIDByCode(ctx, identity.AppCode)
		})
	default:
		return "", nil
	}
}
