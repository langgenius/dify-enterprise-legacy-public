package data

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroup"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroupjoin"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	reflectHelper "github.com/langgenius/dify-enterprise/pkg/util/reflect"
)

type memberGroupRepo struct {
	data   *Data
	logger *slog.Logger
}

func convertMemberGroupToBiz(group *enterprise_ent.MemberGroup) *biz.MemberGroup {
	return &biz.MemberGroup{
		ID:    group.ID.String(),
		Name:  group.Name,
		Order: group.SortOrder,
	}
}

func NewMemberGroupRepo(data *Data, logger *slog.Logger) biz.MemberGroupRepo {
	return &memberGroupRepo{
		data:   data,
		logger: logger,
	}
}

func (m *memberGroupRepo) buildSelector(selector *biz.MemberGroupSelector) ([]predicate.MemberGroup, error) {
	predicates := make([]predicate.MemberGroup, 0, 5)
	if selector == nil {
		return predicates, nil
	}

	if selector.Name != nil && *selector.Name != "" {
		predicates = append(predicates, membergroup.NameEQ(*selector.Name))
	}

	if selector.NameIn != nil {
		predicates = append(predicates, membergroup.NameIn(selector.NameIn...))
	}

	if selector.NameContains != nil && *selector.NameContains != "" {
		predicates = append(predicates, membergroup.NameContains(*selector.NameContains))
	}

	if selector.ID != nil && *selector.ID != "" {
		groupUUID, err := uuid.Parse(*selector.ID)
		if err != nil {
			return nil, err
		}
		predicates = append(predicates, membergroup.ID(groupUUID))
	}

	if selector.IDIn != nil {
		ids := make([]uuid.UUID, len(selector.IDIn))
		for i, id := range selector.IDIn {
			groupUUID, err := uuid.Parse(id)
			if err != nil {
				return nil, err
			}
			ids[i] = groupUUID
		}
		predicates = append(predicates, membergroup.IDIn(ids...))
	}

	if selector.IDNotEQ != nil && *selector.IDNotEQ != "" {
		groupUUID, err := uuid.Parse(*selector.IDNotEQ)
		if err != nil {
			return nil, err
		}
		predicates = append(predicates, membergroup.IDNEQ(groupUUID))
	}

	if selector.Order != nil {
		predicates = append(predicates, membergroup.SortOrder(*selector.Order))
	}

	return predicates, nil
}

func (m *memberGroupRepo) Get(ctx context.Context, selector *biz.MemberGroupSelector) (*biz.MemberGroup, error) {
	predicates, err := m.buildSelector(selector)
	if err != nil {
		return nil, err
	}

	group, err := m.data.enterpriseClient.MemberGroup.Query().
		Where(predicates...).
		First(ctx)
	if err != nil {
		return nil, err
	}
	return convertMemberGroupToBiz(group), nil
}

func (m *memberGroupRepo) List(ctx context.Context, selector *biz.MemberGroupSelector, offset int, limit int) ([]*biz.MemberGroup, error) {
	predicates, err := m.buildSelector(selector)
	if err != nil {
		return nil, err
	}

	query := m.data.enterpriseClient.MemberGroup.Query().
		Where(predicates...).
		Order(enterprise_ent.Desc(membergroup.FieldCreatedAt), enterprise_ent.Asc(membergroup.FieldID)).
		Offset(offset)
	if limit > 0 {
		query = query.Limit(limit)
	}

	groups, err := query.All(ctx)
	if err != nil {
		return nil, err
	}

	groupData := make([]*biz.MemberGroup, len(groups))
	for i, group := range groups {
		groupData[i] = convertMemberGroupToBiz(group)
	}
	return groupData, nil
}

func (m *memberGroupRepo) Count(ctx context.Context, selector *biz.MemberGroupSelector) (int, error) {
	predicates, err := m.buildSelector(selector)
	if err != nil {
		return 0, err
	}
	count, err := m.data.enterpriseClient.MemberGroup.Query().
		Where(predicates...).
		Count(ctx)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (m *memberGroupRepo) Exists(ctx context.Context, selector *biz.MemberGroupSelector) (bool, error) {
	predicates, err := m.buildSelector(selector)
	if err != nil {
		return false, err
	}
	res, err := m.data.enterpriseClient.MemberGroup.Query().
		Where(predicates...).
		Exist(ctx)
	if err != nil {
		return false, err
	}
	return res, nil
}

func (m *memberGroupRepo) Create(ctx context.Context, fields *biz.MemberGroupFields) (*biz.MemberGroup, error) {
	query := m.data.enterpriseClient.MemberGroup.Create()

	if err := reflectHelper.ForEachVisibleField(fields, func(field reflect.StructField, value reflect.Value) error {
		if value.IsNil() {
			return fmt.Errorf("field %s is nil", field.Name)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	query.SetName(*fields.Name).SetSortOrder(*fields.Order)

	ret, err := query.Save(ctx)
	if err != nil {
		return nil, err
	}
	return convertMemberGroupToBiz(ret), nil
}

func (m *memberGroupRepo) Delete(ctx context.Context, selector *biz.MemberGroupSelector) error {
	predicates, err := m.buildSelector(selector)
	if err != nil {
		return err
	}

	_, err = m.data.enterpriseClient.MemberGroup.Delete().
		Where(predicates...).
		Exec(ctx)
	if err != nil {
		return err
	}

	return nil
}

func (m *memberGroupRepo) Update(ctx context.Context, selector *biz.MemberGroupSelector, fields *biz.MemberGroupFields) error {
	predicates, err := m.buildSelector(selector)
	if err != nil {
		return err
	}
	query := m.data.enterpriseClient.MemberGroup.Update().Where(predicates...)

	if fields.Name != nil {
		query.SetName(*fields.Name)
	}

	if fields.Order != nil {
		query.SetSortOrder(*fields.Order)
	}

	_, err = query.Save(ctx)
	if err != nil {
		return err
	}

	return nil
}

func (m *memberGroupRepo) ConvertMemberGroupToGroupData(ctx context.Context, group *biz.MemberGroup) (*biz.GroupData, error) {
	groupUUID, err := uuid.Parse(group.ID)
	if err != nil {
		return nil, err
	}

	groupSize, err := m.data.enterpriseClient.MemberGroupJoin.Query().
		Where(membergroupjoin.MemberGroupID(groupUUID)).
		Count(ctx)
	if err != nil {
		return nil, err
	}

	return &biz.GroupData{
		ID:        group.ID,
		Name:      group.Name,
		GroupSize: groupSize,
	}, nil

}

func (m *memberGroupRepo) GetMaxOrderIndex(ctx context.Context) (int, error) {
	maxOrder, err := m.data.enterpriseClient.MemberGroup.Query().
		Order(enterprise_ent.Desc(membergroup.FieldSortOrder)).
		First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return -1, nil
		}
		return -1, err
	}
	return maxOrder.SortOrder, nil
}
