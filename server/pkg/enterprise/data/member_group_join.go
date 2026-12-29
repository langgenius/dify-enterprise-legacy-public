package data

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"slices"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/account"
	data2 "github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyaccount"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroup"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroupjoin"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	reflectHelper "github.com/langgenius/dify-enterprise/pkg/util/reflect"
)

const countMembersBatchSize = 1000

type memberGroupJoinRepo struct {
	data             *Data
	stagingThreshold int
	stagingMax       int
	logger           *slog.Logger
}

func NewMemberGroupJoinRepo(data *Data, logger *slog.Logger) biz.MemberGroupJoinRepo {
	stagingThreshold := data2.DefaultStagingThreshold
	stagingMax := data2.DefaultStagingMaxCandidates

	return &memberGroupJoinRepo{
		data:             data,
		stagingThreshold: stagingThreshold,
		stagingMax:       stagingMax,
		logger:           logger,
	}
}

func (m *memberGroupJoinRepo) logStagingFailure(ctx context.Context, err error, candidateSize int, scopeType string) {
	stagingCtx := data2.ExtractAccountFilterStagingFailureContext(err, m.stagingThreshold, m.stagingMax)
	m.logger.ErrorContext(
		ctx,
		"account filter staging failed",
		"candidate_size", candidateSize,
		"threshold", stagingCtx.Threshold,
		"max_candidates", stagingCtx.MaxCandidates,
		"scope_type", scopeType,
		"request_id", stagingCtx.RequestID,
		"error", err,
	)
}

func convertMemberGroupJoinTobiz(mg *enterprise_ent.MemberGroupJoin) *biz.MemberGroupJoin {
	return &biz.MemberGroupJoin{
		ID:            mg.ID.String(),
		AccountID:     mg.AccountID.String(),
		MemberGroupID: mg.MemberGroupID.String(),
	}
}

func (m *memberGroupJoinRepo) buildSelector(ctx context.Context, selector *biz.MemberGroupJoinSelector) ([]predicate.MemberGroupJoin, error) {
	predicates := make([]predicate.MemberGroupJoin, 0, 8)
	if selector == nil {
		return predicates, nil
	}

	// ID
	if selector.ID != nil && *selector.ID != "" {
		id, err := uuid.Parse(*selector.ID)
		if err != nil {
			return nil, err
		}
		predicates = append(predicates, membergroupjoin.ID(id))
	}

	if selector.IDIn != nil {
		ids := make([]uuid.UUID, len(selector.IDIn))
		for i, id := range selector.IDIn {
			parsedID, err := uuid.Parse(id)
			if err != nil {
				return nil, err
			}
			ids[i] = parsedID
		}
		predicates = append(predicates, membergroupjoin.IDIn(ids...))
	}

	// AccountID
	if selector.AccountID != nil && *selector.AccountID != "" {
		accountID, err := uuid.Parse(*selector.AccountID)
		if err != nil {
			return nil, err
		}
		predicates = append(predicates, membergroupjoin.AccountID(accountID))
	}

	if selector.AccountIDIn != nil {
		accountIDs := make([]uuid.UUID, len(selector.AccountIDIn))
		for i, accountID := range selector.AccountIDIn {
			parsedID, err := uuid.Parse(accountID)
			if err != nil {
				return nil, err
			}
			accountIDs[i] = parsedID
		}
		predicates = append(predicates, membergroupjoin.AccountIDIn(accountIDs...))
	}

	if selector.AccountIDNotIn != nil {
		accountIDs := make([]uuid.UUID, len(selector.AccountIDNotIn))
		for i, accountID := range selector.AccountIDNotIn {
			parsedID, err := uuid.Parse(accountID)
			if err != nil {
				return nil, err
			}
			accountIDs[i] = parsedID
		}
		predicates = append(predicates, membergroupjoin.AccountIDNotIn(accountIDs...))
	}

	// MemberGroupID
	if selector.MemberGroupID != nil && *selector.MemberGroupID != "" {
		memberGroupID, err := uuid.Parse(*selector.MemberGroupID)
		if err != nil {
			return nil, err
		}
		predicates = append(predicates, membergroupjoin.MemberGroupID(memberGroupID))
	}

	if selector.MemberGroupIDIn != nil {
		memberGroupIDs := make([]uuid.UUID, len(selector.MemberGroupIDIn))
		for i, memberGroupID := range selector.MemberGroupIDIn {
			parsedID, err := uuid.Parse(memberGroupID)
			if err != nil {
				return nil, err
			}
			memberGroupIDs[i] = parsedID
		}
		predicates = append(predicates, membergroupjoin.MemberGroupIDIn(memberGroupIDs...))
	}

	if selector.MemberGroupIDNotIn != nil {
		memberGroupIDs := make([]uuid.UUID, len(selector.MemberGroupIDNotIn))
		for i, memberGroupID := range selector.MemberGroupIDNotIn {
			parsedID, err := uuid.Parse(memberGroupID)
			if err != nil {
				return nil, err
			}
			memberGroupIDs[i] = parsedID
		}
		predicates = append(predicates, membergroupjoin.MemberGroupIDNotIn(memberGroupIDs...))
	}

	return predicates, nil
}

func (m *memberGroupJoinRepo) Get(ctx context.Context, selector *biz.MemberGroupJoinSelector) (*biz.MemberGroupJoin, error) {
	predicates, err := m.buildSelector(ctx, selector)
	if err != nil {
		return nil, err
	}

	join, err := m.data.enterpriseClient.MemberGroupJoin.Query().
		Where(predicates...).
		First(ctx)
	if err != nil {
		return nil, err
	}
	return convertMemberGroupJoinTobiz(join), nil
}

func (m *memberGroupJoinRepo) List(ctx context.Context, selector *biz.MemberGroupJoinSelector, offset int, limit int) ([]*biz.MemberGroupJoin, error) {
	predicates, err := m.buildSelector(ctx, selector)
	if err != nil {
		return nil, err
	}
	query := m.data.enterpriseClient.MemberGroupJoin.Query().
		Where(predicates...).
		Order(enterprise_ent.Desc(membergroupjoin.FieldCreatedAt), enterprise_ent.Asc(membergroupjoin.FieldID)).
		Offset(offset)
	if limit > 0 {
		query = query.Limit(limit)
	}

	joins, err := query.All(ctx)
	if err != nil {
		return nil, err
	}

	memberGroupJoins := make([]*biz.MemberGroupJoin, 0, len(joins))
	for _, join := range joins {
		memberGroupJoins = append(memberGroupJoins, convertMemberGroupJoinTobiz(join))
	}
	return memberGroupJoins, nil
}

func (m *memberGroupJoinRepo) Count(ctx context.Context, selector *biz.MemberGroupJoinSelector) (int, error) {
	predicates, err := m.buildSelector(ctx, selector)
	if err != nil {
		return 0, err
	}
	count, err := m.data.enterpriseClient.MemberGroupJoin.Query().
		Where(predicates...).
		Count(ctx)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (m *memberGroupJoinRepo) Exist(ctx context.Context, selector *biz.MemberGroupJoinSelector) (bool, error) {
	predicates, err := m.buildSelector(ctx, selector)
	if err != nil {
		return false, err
	}
	res, err := m.data.enterpriseClient.MemberGroupJoin.Query().
		Where(predicates...).
		Exist(ctx)
	if err != nil {
		return false, err
	}
	return res, nil
}

func (m *memberGroupJoinRepo) Delete(ctx context.Context, selector *biz.MemberGroupJoinSelector) error {
	predicates, err := m.buildSelector(ctx, selector)
	if err != nil {
		return err
	}
	_, err = m.data.enterpriseClient.MemberGroupJoin.Delete().
		Where(predicates...).
		Exec(ctx)
	if err != nil {
		return err
	}
	return nil
}

func (m *memberGroupJoinRepo) Create(ctx context.Context, fields *biz.MemberGroupJoinFields) (*biz.MemberGroupJoin, error) {
	query := m.data.enterpriseClient.MemberGroupJoin.Create()

	if err := reflectHelper.ForEachVisibleField(fields, func(field reflect.StructField, value reflect.Value) error {
		if value.IsNil() {
			return fmt.Errorf("field %s is nil", field.Name)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	accountUUID, err := uuid.Parse(*fields.AccountID)
	if err != nil {
		return nil, err
	}
	memberGroupUUID, err := uuid.Parse(*fields.MemberGroupID)
	if err != nil {
		return nil, err
	}
	query.SetAccountID(accountUUID).
		SetMemberGroupID(memberGroupUUID)

	join, err := query.Save(ctx)
	if err != nil {
		return nil, err
	}
	return convertMemberGroupJoinTobiz(join), nil
}

func (m *memberGroupJoinRepo) Update(ctx context.Context, selector *biz.MemberGroupJoinSelector, fields *biz.MemberGroupJoinFields) error {
	predicates, err := m.buildSelector(ctx, selector)
	if err != nil {
		return err
	}

	query := m.data.enterpriseClient.MemberGroupJoin.Update().Where(predicates...)
	if fields.AccountID != nil {
		accountUUID, err := uuid.Parse(*fields.AccountID)
		if err != nil {
			return err
		}
		query.SetAccountID(accountUUID)
	}
	if fields.MemberGroupID != nil {
		memberGroupUUID, err := uuid.Parse(*fields.MemberGroupID)
		if err != nil {
			return err
		}
		query.SetMemberGroupID(memberGroupUUID)
	}

	_, err = query.Save(ctx)
	if err != nil {
		return err
	}
	return nil
}

func (m *memberGroupJoinRepo) ConvertJoinToMemberGroup(ctx context.Context, join *biz.MemberGroupJoin) (*biz.MemberGroup, error) {
	groupUUID, err := uuid.Parse(join.MemberGroupID)
	if err != nil {
		return nil, err
	}
	group, err := m.data.enterpriseClient.MemberGroup.Get(ctx, groupUUID)
	if err != nil {
		return nil, err
	}
	return &biz.MemberGroup{
		ID:   group.ID.String(),
		Name: group.Name,
	}, nil
}

func (m *memberGroupJoinRepo) ConvertJoinToAccountData(ctx context.Context, join *biz.MemberGroupJoin) (*account.AccountData, error) {
	accountUUID, err := uuid.Parse(join.AccountID)
	if err != nil {
		return nil, err
	}
	acc, err := m.data.difyClient.DifyAccount.Get(ctx, accountUUID)
	if err != nil {
		return nil, err
	}
	avatar := ""
	if acc.Avatar != nil {
		avatar = *acc.Avatar
	}
	return &account.AccountData{
		ID:     acc.ID.String(),
		Name:   acc.Name,
		Email:  acc.Email,
		Avatar: avatar,
	}, nil
}

func (m *memberGroupJoinRepo) FindAllByMemberID(ctx context.Context, memberID string) ([]*biz.MemberGroup, error) {
	memberUUID, err := uuid.Parse(memberID)
	if err != nil {
		return nil, err
	}

	joins, err := m.data.enterpriseClient.MemberGroupJoin.Query().
		Where(membergroupjoin.AccountID(memberUUID)).
		All(ctx)
	if err != nil {
		return nil, err
	}

	if len(joins) == 0 {
		return []*biz.MemberGroup{}, nil
	}

	// Collect all group IDs for batch query
	groupIDs := make([]uuid.UUID, len(joins))
	for i, join := range joins {
		groupIDs[i] = join.MemberGroupID
	}

	// Batch fetch all groups
	groups, err := m.data.enterpriseClient.MemberGroup.Query().
		Where(membergroup.IDIn(groupIDs...)).
		All(ctx)
	if err != nil {
		return nil, err
	}

	result := make([]*biz.MemberGroup, len(groups))
	for i, group := range groups {
		result[i] = &biz.MemberGroup{
			ID:   group.ID.String(),
			Name: group.Name,
		}
	}
	return result, nil
}

func (m *memberGroupJoinRepo) FindAllByMemberIDs(ctx context.Context, memberIDs []string) (map[string][]*biz.MemberGroup, error) {
	if len(memberIDs) == 0 {
		return map[string][]*biz.MemberGroup{}, nil
	}

	memberUUIDs := make([]uuid.UUID, 0, len(memberIDs))
	seenMembers := make(map[uuid.UUID]struct{}, len(memberIDs))
	result := make(map[string][]*biz.MemberGroup, len(memberIDs))
	for _, memberID := range memberIDs {
		memberUUID, err := uuid.Parse(memberID)
		if err != nil {
			return nil, err
		}
		if _, exists := seenMembers[memberUUID]; exists {
			continue
		}
		seenMembers[memberUUID] = struct{}{}
		memberUUIDs = append(memberUUIDs, memberUUID)
		result[memberUUID.String()] = []*biz.MemberGroup{}
	}

	joins, err := m.data.enterpriseClient.MemberGroupJoin.Query().
		Where(membergroupjoin.AccountIDIn(memberUUIDs...)).
		Order(enterprise_ent.Desc(membergroupjoin.FieldCreatedAt), enterprise_ent.Asc(membergroupjoin.FieldID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	if len(joins) == 0 {
		return result, nil
	}

	groupIDs := make([]uuid.UUID, 0, len(joins))
	seenGroups := make(map[uuid.UUID]struct{}, len(joins))
	for _, join := range joins {
		if _, exists := seenGroups[join.MemberGroupID]; exists {
			continue
		}
		seenGroups[join.MemberGroupID] = struct{}{}
		groupIDs = append(groupIDs, join.MemberGroupID)
	}

	groupMap := make(map[uuid.UUID]*biz.MemberGroup, len(groupIDs))
	for batch := range slices.Chunk(groupIDs, countMembersBatchSize) {
		groups, err := m.data.enterpriseClient.MemberGroup.Query().
			Where(membergroup.IDIn(batch...)).
			All(ctx)
		if err != nil {
			return nil, err
		}
		for _, group := range groups {
			groupMap[group.ID] = &biz.MemberGroup{
				ID:   group.ID.String(),
				Name: group.Name,
			}
		}
	}

	type memberGroupKey struct {
		accountID uuid.UUID
		groupID   uuid.UUID
	}
	seenPairs := make(map[memberGroupKey]struct{}, len(joins))
	for _, join := range joins {
		group, ok := groupMap[join.MemberGroupID]
		if !ok {
			continue
		}
		pair := memberGroupKey{accountID: join.AccountID, groupID: join.MemberGroupID}
		if _, dup := seenPairs[pair]; dup {
			continue
		}
		seenPairs[pair] = struct{}{}
		accountKey := join.AccountID.String()
		result[accountKey] = append(result[accountKey], &biz.MemberGroup{
			ID:   group.ID,
			Name: group.Name,
		})
	}

	return result, nil
}

func (m *memberGroupJoinRepo) FindAllByGroupIDWithCleanup(ctx context.Context, groupID string) ([]*account.AccountData, error) {
	groupUUID, err := uuid.Parse(groupID)
	if err != nil {
		return nil, err
	}

	joins, err := m.data.enterpriseClient.MemberGroupJoin.Query().
		Where(membergroupjoin.MemberGroupID(groupUUID)).
		All(ctx)
	if err != nil {
		return nil, err
	}

	if len(joins) == 0 {
		return []*account.AccountData{}, nil
	}

	// Collect all account IDs for batch query
	accountIDs := make([]uuid.UUID, len(joins))
	accountIDSet := make(map[uuid.UUID]struct{}, len(joins))
	for i, join := range joins {
		accountIDs[i] = join.AccountID
		accountIDSet[join.AccountID] = struct{}{}
	}

	// Batch fetch all accounts
	filterPredicate, cleanup, strategyErr := data2.BuildAccountFilterInPredicate(
		ctx,
		m.data.Driver,
		m.logger,
		m.data.difyClient,
		difyaccount.FieldID,
		accountIDs,
		data2.AccountFilterScopeGroupMembers,
		m.stagingThreshold,
		m.stagingMax,
	)
	if strategyErr != nil {
		m.logStagingFailure(ctx, strategyErr, len(accountIDs), data2.AccountFilterScopeGroupMembers)
		return nil, strategyErr
	}
	defer cleanup()

	accounts, err := m.data.difyClient.DifyAccount.Query().
		Where(filterPredicate).
		All(ctx)
	if err != nil {
		return nil, err
	}

	// Track found accounts and identify orphaned entries
	foundAccountIDs := make(map[uuid.UUID]struct{}, len(accounts))
	for _, account := range accounts {
		foundAccountIDs[account.ID] = struct{}{}
	}

	// Delete orphaned member_group_join entries (accounts that no longer exist in dify)
	var orphanedIDs []uuid.UUID
	for accountID := range accountIDSet {
		if _, exists := foundAccountIDs[accountID]; !exists {
			orphanedIDs = append(orphanedIDs, accountID)
		}
	}
	if len(orphanedIDs) > 0 {
		m.logger.Warn("found orphaned member_group_join entries, cleaning up",
			"group_id", groupID,
			"orphaned_account_ids", orphanedIDs,
		)
		_, delErr := m.data.enterpriseClient.MemberGroupJoin.Delete().
			Where(
				membergroupjoin.MemberGroupID(groupUUID),
				membergroupjoin.AccountIDIn(orphanedIDs...),
			).Exec(ctx)
		if delErr != nil {
			m.logger.Error("failed to delete orphaned member_group_join entries", "error", delErr)
		}
	}

	result := make([]*account.AccountData, len(accounts))
	for i, acc := range accounts {
		avatar := ""
		if acc.Avatar != nil {
			avatar = *acc.Avatar
		}
		result[i] = &account.AccountData{
			ID:     acc.ID.String(),
			Name:   acc.Name,
			Email:  acc.Email,
			Avatar: avatar,
		}
	}
	return result, nil
}

func (m *memberGroupJoinRepo) FindAccountIDsByGroupID(ctx context.Context, groupID string) ([]string, error) {
	groupUUID, err := uuid.Parse(groupID)
	if err != nil {
		return nil, err
	}

	accountIDs, err := m.data.enterpriseClient.MemberGroupJoin.Query().
		Where(membergroupjoin.MemberGroupID(groupUUID)).
		Unique(true).
		Select(membergroupjoin.FieldAccountID).
		Strings(ctx)
	if err != nil {
		return nil, err
	}
	return accountIDs, nil
}

func (m *memberGroupJoinRepo) BatchCountMembersByGroupIDs(ctx context.Context, groupIDs []string) (map[string]int, error) {
	groupUUIDs := make([]uuid.UUID, len(groupIDs))
	for i, groupID := range groupIDs {
		groupUUID, err := uuid.Parse(groupID)
		if err != nil {
			return nil, err
		}
		groupUUIDs[i] = groupUUID
	}

	counts := make(map[string]int, len(groupIDs))
	// Query in batches: PostgreSQL and MySQL/TiDB reject statements with more
	// than 65535 bind parameters, and SCIM can sync more groups than that.
	for batch := range slices.Chunk(groupUUIDs, countMembersBatchSize) {
		var results []struct {
			GroupID uuid.UUID `json:"member_group_id"`
			Count   int       `json:"count"`
		}
		err := m.data.enterpriseClient.MemberGroupJoin.Query().
			Where(membergroupjoin.MemberGroupIDIn(batch...)).
			GroupBy(membergroupjoin.FieldMemberGroupID).
			Aggregate(enterprise_ent.Count()).
			Scan(ctx, &results)
		if err != nil {
			return nil, err
		}
		for _, res := range results {
			counts[res.GroupID.String()] = res.Count
		}
	}
	for _, id := range groupIDs {
		if _, exists := counts[id]; !exists {
			counts[id] = 0
		}
	}
	return counts, nil
}

func (m *memberGroupJoinRepo) GetRootMembers(ctx context.Context) ([]*account.AccountData, error) {
	// find all accounts that has ever joined any group
	var toBeExcluded []uuid.UUID
	err := m.data.enterpriseClient.MemberGroupJoin.Query().
		Unique(true).
		Select(membergroupjoin.FieldAccountID).
		Scan(ctx, &toBeExcluded)
	if err != nil {
		return nil, err
	}

	query := m.data.difyClient.DifyAccount.Query()
	if len(toBeExcluded) > 0 {
		filterPredicate, cleanup, strategyErr := data2.BuildAccountFilterNotInPredicate(
			ctx,
			m.data.Driver,
			m.logger,
			m.data.difyClient,
			difyaccount.FieldID,
			toBeExcluded,
			data2.AccountFilterScopeRootMembers,
			m.stagingThreshold,
			m.stagingMax,
		)
		if strategyErr != nil {
			m.logStagingFailure(ctx, strategyErr, len(toBeExcluded), data2.AccountFilterScopeRootMembers)
			return nil, strategyErr
		}
		defer cleanup()
		query = query.Where(filterPredicate)
	}
	accounts, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	rootMembers := make([]*account.AccountData, 0, len(accounts))
	for _, acc := range accounts {
		avatar := ""
		if acc.Avatar != nil {
			avatar = *acc.Avatar
		}
		rootMembers = append(rootMembers, &account.AccountData{
			ID:     acc.ID.String(),
			Name:   acc.Name,
			Email:  acc.Email,
			Avatar: avatar,
		})
	}

	return rootMembers, nil
}
