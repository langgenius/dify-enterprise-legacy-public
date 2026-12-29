package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/enforcement"
	"github.com/redis/go-redis/v9"
)

const (
	rpmWindow      = 60 * time.Second
	rpmKeyTTL      = rpmWindow + 5*time.Second // slight margin so the current bucket isn't pruned mid-window
	concurrencyTTL = 3 * time.Minute
)

// concurrencyScriptTTLMs is the PEXPIRE value passed to the concurrency Lua
// script. Must be >= concurrencyTTL so stale markers are pruned before the
// ZSET key itself expires.
var concurrencyScriptTTLMs = strconv.FormatInt(concurrencyTTL.Milliseconds()+5000, 10)

func groupRPMBucketKey(groupID string, unixSecond int64) string {
	return fmt.Sprintf("rg:runtime:rpm:group:%s:%d", groupID, unixSecond)
}

func groupConcurrencyKey(groupID string) string {
	return fmt.Sprintf("rg:runtime:concurrency:group:%s", groupID)
}

type TriggeredLimit struct {
	GroupID   string
	LimitType v1.LimitType
	Action    v1.LimitAction
	Threshold int64
}

type Tracker struct {
	redis      redis.UniversalClient
	logger     *slog.Logger
	mechanisms map[v1.LimitType]enforcement.LimitMechanism
	strategies map[v1.LimitAction]enforcement.ActionStrategy
}

type Admission struct {
	Marker              string
	ConcurrencyGroupIDs []string
}

type Decision struct {
	Admission       *Admission
	Blocked         bool
	BlockGroupID    string
	BlockReason     string
	TriggeredLimits []TriggeredLimit
}

func NewTracker(redisClient redis.UniversalClient, tokenReader enforcement.TokenStateReader, logger *slog.Logger) *Tracker {
	if logger == nil {
		logger = slog.Default()
	}
	t := &Tracker{
		redis:      redisClient,
		logger:     logger,
		mechanisms: make(map[v1.LimitType]enforcement.LimitMechanism),
		strategies: make(map[v1.LimitAction]enforcement.ActionStrategy),
	}
	if redisClient != nil {
		t.RegisterMechanism(newRPMMechanism(redisClient, logger))
		t.RegisterMechanism(newConcurrencyMechanism(redisClient, logger))
		if tokenReader != nil {
			t.RegisterMechanism(&tokenMechanism{redis: redisClient, reader: tokenReader, logger: logger})
		}
	}
	for _, strategy := range enforcement.DefaultStrategies() {
		t.RegisterStrategy(strategy)
	}
	return t
}

func (t *Tracker) RegisterMechanism(m enforcement.LimitMechanism) {
	t.mechanisms[m.Type()] = m
}

func (t *Tracker) RegisterStrategy(s enforcement.ActionStrategy) {
	t.strategies[s.Action()] = s
}

func (t *Tracker) AdmitRequest(ctx context.Context, appID string, groups []enforcement.ResolvedGroup) (*Decision, error) {
	if t == nil || t.redis == nil || len(groups) == 0 {
		return &Decision{}, nil
	}
	orderedGroups := sortAdmissionGroups(groups)
	now := time.Now().UTC()
	marker := fmt.Sprintf("%s:%s", appID, uuid.NewString())
	rollbacks := make([]func(), 0, len(groups))
	triggered := make([]TriggeredLimit, 0, len(groups))
	admittedConcurrencyGroupIDs := make([]string, 0, len(groups))
	seenConcurrencyGroupIDs := make(map[string]struct{}, len(groups))

	rollback := func() {
		for _, fn := range rollbacks {
			if fn != nil {
				fn()
			}
		}
	}

	for _, group := range orderedGroups {
		for _, limit := range sortLimitsForAdmission(group.Limits) {
			mechanism, ok := t.mechanisms[limit.Type]
			if !ok {
				continue
			}
			strategy, ok := t.strategies[limit.Action]
			if !ok {
				continue
			}
			decision := strategy.Apply(ctx, enforcement.AdmissionContext{
				Now:          now,
				Marker:       marker,
				GroupID:      group.ID,
				MembershipID: group.MembershipID,
				AppID:        appID,
			}, mechanism, limit)
			if decision.Err != nil {
				rollback()
				return nil, decision.Err
			}
			if decision.Triggered {
				triggered = append(triggered, TriggeredLimit{GroupID: group.ID, LimitType: limit.Type, Action: limit.Action, Threshold: limit.Threshold})
			}
			if decision.Rollback != nil {
				rollbacks = append(rollbacks, decision.Rollback)
			}
			if decision.ReleaseOnDone != nil {
				if limit.Type == v1.LimitType_LIMIT_TYPE_CONCURRENCY {
					if _, seen := seenConcurrencyGroupIDs[group.ID]; !seen {
						seenConcurrencyGroupIDs[group.ID] = struct{}{}
						admittedConcurrencyGroupIDs = append(admittedConcurrencyGroupIDs, group.ID)
					}
				}
			}
			if !decision.Allowed {
				rollback()
				return &Decision{Blocked: true, BlockGroupID: group.ID, BlockReason: v1.LimitType_name[int32(limit.Type)], TriggeredLimits: triggered}, nil
			}
		}
	}

	decision := &Decision{TriggeredLimits: triggered}
	if len(admittedConcurrencyGroupIDs) > 0 {
		decision.Admission = &Admission{Marker: marker, ConcurrencyGroupIDs: admittedConcurrencyGroupIDs}
	}
	return decision, nil
}

func (t *Tracker) ReleaseRequest(ctx context.Context, admission *Admission) error {
	if t == nil || t.redis == nil || admission == nil || admission.Marker == "" || len(admission.ConcurrencyGroupIDs) == 0 {
		return nil
	}
	for _, groupID := range admission.ConcurrencyGroupIDs {
		if groupID == "" {
			continue
		}
		if err := t.redis.ZRem(ctx, groupConcurrencyKey(groupID), admission.Marker).Err(); err != nil {
			return err
		}
	}
	return nil
}

func (t *Tracker) CurrentRPM(ctx context.Context, groupID string, now time.Time) (int64, error) {
	if t == nil || t.redis == nil || groupID == "" {
		return 0, nil
	}
	keys := rpmWindowKeys(groupID, now.Unix())
	pipe := t.redis.Pipeline()
	cmds := make([]*redis.StringSliceCmd, len(keys))
	for i, key := range keys {
		cmds[i] = pipe.HVals(ctx, key)
	}
	if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, redis.Nil) {
		return 0, err
	}
	var total int64
	for _, cmd := range cmds {
		vals, err := cmd.Result()
		if err != nil {
			continue
		}
		for _, v := range vals {
			n, _ := strconv.ParseInt(v, 10, 64)
			total += n
		}
	}
	return total, nil
}

func (t *Tracker) CurrentRPMAll(ctx context.Context, groupID string, now time.Time) (map[string]int64, error) {
	if t == nil || t.redis == nil || groupID == "" {
		return nil, nil
	}
	keys := rpmWindowKeys(groupID, now.Unix())
	pipe := t.redis.Pipeline()
	cmds := make([]*redis.MapStringStringCmd, len(keys))
	for i, key := range keys {
		cmds[i] = pipe.HGetAll(ctx, key)
	}
	if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}
	result := make(map[string]int64)
	for _, cmd := range cmds {
		vals, err := cmd.Result()
		if err != nil {
			continue
		}
		for appID, countStr := range vals {
			n, _ := strconv.ParseInt(countStr, 10, 64)
			result[appID] += n
		}
	}
	return result, nil
}

func (t *Tracker) CurrentConcurrency(ctx context.Context, groupID string, now time.Time) (int64, error) {
	if t == nil || t.redis == nil || groupID == "" {
		return 0, nil
	}
	key := groupConcurrencyKey(groupID)
	cutoff := strconv.FormatInt(now.Add(-concurrencyTTL).UnixMilli(), 10)
	if err := t.redis.ZRemRangeByScore(ctx, key, "-inf", cutoff).Err(); err != nil {
		return 0, err
	}
	return t.redis.ZCard(ctx, key).Result()
}

// CurrentConcurrencyAll returns active concurrency per appID. Read-only — no stale entry pruning.
// Pruning happens on each admission write; PEXPIRE on the ZSET handles final GC.
func (t *Tracker) CurrentConcurrencyAll(ctx context.Context, groupID string, now time.Time) (map[string]int64, error) {
	if t == nil || t.redis == nil || groupID == "" {
		return nil, nil
	}
	key := groupConcurrencyKey(groupID)
	cutoffMs := strconv.FormatInt(now.Add(-concurrencyTTL).UnixMilli(), 10)
	members, err := t.redis.ZRangeByScore(ctx, key, &redis.ZRangeBy{
		Min: cutoffMs,
		Max: "+inf",
	}).Result()
	if err != nil {
		return nil, err
	}
	result := make(map[string]int64)
	for _, member := range members {
		parts := strings.SplitN(member, ":", 2)
		if len(parts) == 2 && parts[0] != "" {
			result[parts[0]]++
		}
	}
	return result, nil
}

func sortAdmissionGroups(groups []enforcement.ResolvedGroup) []enforcement.ResolvedGroup {
	orderedGroups := append([]enforcement.ResolvedGroup(nil), groups...)
	sort.Slice(orderedGroups, func(i, j int) bool {
		if orderedGroups[i].ID == orderedGroups[j].ID {
			return orderedGroups[i].MembershipID < orderedGroups[j].MembershipID
		}
		return orderedGroups[i].ID < orderedGroups[j].ID
	})
	return orderedGroups
}

// sortLimitsForAdmission returns limits with TOKEN first so a token block
// short-circuits before any RPM/concurrency Redis writes.
func sortLimitsForAdmission(limits []enforcement.Limit) []enforcement.Limit {
	hasToken := false
	for _, l := range limits {
		if l.Type == v1.LimitType_LIMIT_TYPE_TOKEN {
			hasToken = true
			break
		}
	}
	if !hasToken {
		return limits
	}
	result := make([]enforcement.Limit, 0, len(limits))
	for _, l := range limits {
		if l.Type == v1.LimitType_LIMIT_TYPE_TOKEN {
			result = append(result, l)
		}
	}
	for _, l := range limits {
		if l.Type != v1.LimitType_LIMIT_TYPE_TOKEN {
			result = append(result, l)
		}
	}
	return result
}

func rpmWindowKeys(groupID string, unixSecond int64) []string {
	bucketCount := int64(rpmWindow / time.Second)
	start := unixSecond - bucketCount + 1
	keys := make([]string, 0, bucketCount)
	for second := start; second <= unixSecond; second++ {
		keys = append(keys, groupRPMBucketKey(groupID, second))
	}
	return keys
}

