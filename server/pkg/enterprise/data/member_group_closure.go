package data

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroup"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroupclosure"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	reflectHelper "github.com/langgenius/dify-enterprise/pkg/util/reflect"
)

type memberGroupClosureRepo struct {
	data   *Data
	logger *slog.Logger
}

func NewMemberGroupClosureRepo(data *Data, logger *slog.Logger) biz.MemberGroupClosureRepo {
	return &memberGroupClosureRepo{
		data:   data,
		logger: logger,
	}
}

func convertMemberGroupClosureToBiz(closure *enterprise_ent.MemberGroupClosure) *biz.MemberGroupClosure {
	return &biz.MemberGroupClosure{
		ID:                closure.ID.String(),
		AncestorGroupID:   closure.AncestorGroupID.String(),
		DescendantGroupID: closure.DescendantGroupID.String(),
		Depth:             closure.Depth,
	}
}

func (m *memberGroupClosureRepo) buildSelector(ctx context.Context, selector *biz.MemberGroupClosureSelector) ([]predicate.MemberGroupClosure, error) {
	predicates := make([]predicate.MemberGroupClosure, 0, 11)
	if selector == nil {
		return predicates, nil
	}

	// ID
	if selector.ID != nil && *selector.ID != "" {
		groupUUID, err := uuid.Parse(*selector.ID)
		if err != nil {
			return nil, err
		}
		predicates = append(predicates, membergroupclosure.ID(groupUUID))
	}

	// IDIn
	if selector.IDIn != nil {
		ids := make([]uuid.UUID, len(selector.IDIn))
		for i, id := range selector.IDIn {
			groupUUID, err := uuid.Parse(id)
			if err != nil {
				return nil, err
			}
			ids[i] = groupUUID
		}
		predicates = append(predicates, membergroupclosure.IDIn(ids...))
	}

	// ansestor
	if selector.AncestorGroupID != nil && *selector.AncestorGroupID != "" {
		ancestorUUID, err := uuid.Parse(*selector.AncestorGroupID)
		if err != nil {
			return nil, err
		}
		predicates = append(predicates, membergroupclosure.AncestorGroupID(ancestorUUID))
	}

	if selector.AncestorGroupIDIn != nil {
		ancestorUUIDs := make([]uuid.UUID, len(selector.AncestorGroupIDIn))
		for i, id := range selector.AncestorGroupIDIn {
			ancestorUUID, err := uuid.Parse(id)
			if err != nil {
				return nil, err
			}
			ancestorUUIDs[i] = ancestorUUID
		}

		predicates = append(predicates, membergroupclosure.AncestorGroupIDIn(ancestorUUIDs...))
	}

	if selector.AncestorGroupIDNotIn != nil {
		ancestorUUIDs := make([]uuid.UUID, len(selector.AncestorGroupIDNotIn))
		for i, id := range selector.AncestorGroupIDNotIn {
			ancestorUUID, err := uuid.Parse(id)
			if err != nil {
				return nil, err
			}
			ancestorUUIDs[i] = ancestorUUID
		}

		predicates = append(predicates, membergroupclosure.AncestorGroupIDNotIn(ancestorUUIDs...))
	}

	// check descendant
	if selector.DescendantGroupID != nil && *selector.DescendantGroupID != "" {
		descendantUUID, err := uuid.Parse(*selector.DescendantGroupID)
		if err != nil {
			return nil, err
		}
		predicates = append(predicates, membergroupclosure.DescendantGroupID(descendantUUID))
	}

	if selector.DescendantGroupIDIn != nil {
		descendantUUIDs := make([]uuid.UUID, len(selector.DescendantGroupIDIn))
		for i, id := range selector.DescendantGroupIDIn {
			descendantUUID, err := uuid.Parse(id)
			if err != nil {
				return nil, err
			}
			descendantUUIDs[i] = descendantUUID
		}
		predicates = append(predicates, membergroupclosure.DescendantGroupIDIn(descendantUUIDs...))
	}

	if selector.DescendantGroupIDNotIn != nil {
		descendantUUIDs := make([]uuid.UUID, len(selector.DescendantGroupIDNotIn))
		for i, id := range selector.DescendantGroupIDNotIn {
			descendantUUID, err := uuid.Parse(id)
			if err != nil {
				return nil, err
			}
			descendantUUIDs[i] = descendantUUID
		}
		predicates = append(predicates, membergroupclosure.DescendantGroupIDNotIn(descendantUUIDs...))
	}

	// depth
	if selector.Depth != nil {
		predicates = append(predicates, membergroupclosure.Depth(*selector.Depth))
	}
	if selector.DepthGt != nil {
		predicates = append(predicates, membergroupclosure.DepthGT(*selector.DepthGt))
	}
	if selector.DepthLt != nil {
		predicates = append(predicates, membergroupclosure.DepthLT(*selector.DepthLt))
	}

	return predicates, nil
}

func (m *memberGroupClosureRepo) Get(ctx context.Context, selector *biz.MemberGroupClosureSelector) (*biz.MemberGroupClosure, error) {
	predicates, err := m.buildSelector(ctx, selector)
	if err != nil {
		return nil, err
	}

	closure, err := m.data.enterpriseClient.MemberGroupClosure.Query().
		Where(predicates...).
		First(ctx)
	if err != nil {
		return nil, err
	}

	return convertMemberGroupClosureToBiz(closure), nil
}

func (m *memberGroupClosureRepo) List(ctx context.Context, selector *biz.MemberGroupClosureSelector, offset int, limit int) ([]*biz.MemberGroupClosure, error) {
	predicates, err := m.buildSelector(ctx, selector)
	if err != nil {
		return nil, err
	}

	query := m.data.enterpriseClient.MemberGroupClosure.Query().
		Where(predicates...).
		Order(enterprise_ent.Desc(membergroupclosure.FieldCreatedAt), enterprise_ent.Asc(membergroupclosure.FieldID)).
		Offset(offset)
	if limit > 0 {
		query = query.Limit(limit)
	}

	closures, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	memberGroupClosures := make([]*biz.MemberGroupClosure, 0, len(closures))
	for _, closure := range closures {
		memberGroupClosures = append(memberGroupClosures, convertMemberGroupClosureToBiz(closure))
	}
	return memberGroupClosures, nil
}

func (m *memberGroupClosureRepo) Count(ctx context.Context, selector *biz.MemberGroupClosureSelector) (int, error) {
	predicates, err := m.buildSelector(ctx, selector)
	if err != nil {
		return 0, err
	}
	count, err := m.data.enterpriseClient.MemberGroupClosure.Query().
		Where(predicates...).
		Count(ctx)
	if err != nil {
		return 0, err
	}

	return count, nil
}

func (m *memberGroupClosureRepo) Exist(ctx context.Context, selector *biz.MemberGroupClosureSelector) (bool, error) {
	predicates, err := m.buildSelector(ctx, selector)
	if err != nil {
		return false, nil
	}

	exist, err := m.data.enterpriseClient.MemberGroupClosure.Query().
		Where(predicates...).
		Exist(ctx)
	if err != nil {
		return false, err
	}
	return exist, nil
}

func (m *memberGroupClosureRepo) Delete(ctx context.Context, selector *biz.MemberGroupClosureSelector) error {
	predicates, err := m.buildSelector(ctx, selector)
	if err != nil {
		return nil
	}

	_, err = m.data.enterpriseClient.MemberGroupClosure.Delete().
		Where(predicates...).
		Exec(ctx)
	if err != nil {
		return err
	}
	return nil
}

func (m *memberGroupClosureRepo) Create(ctx context.Context, fields *biz.MemberGroupClosureFields) (*biz.MemberGroupClosure, error) {
	query := m.data.enterpriseClient.MemberGroupClosure.Create()

	if err := reflectHelper.ForEachVisibleField(fields, func(field reflect.StructField, value reflect.Value) error {
		if value.IsNil() {
			return fmt.Errorf("field %s is nil", field.Name)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	ancestorUUID, err := uuid.Parse(*fields.AncestorGroupID)
	if err != nil {
		return nil, err
	}
	descendantUUID, err := uuid.Parse(*fields.DescendantGroupID)
	if err != nil {
		return nil, err
	}

	query.SetAncestorGroupID(ancestorUUID).
		SetDescendantGroupID(descendantUUID).
		SetDepth(*fields.Depth)

	closure, err := query.Save(ctx)
	if err != nil {
		return nil, err
	}
	return convertMemberGroupClosureToBiz(closure), nil
}

func (m *memberGroupClosureRepo) Update(ctx context.Context, selector *biz.MemberGroupClosureSelector, fields *biz.MemberGroupClosureFields) error {
	predicates, err := m.buildSelector(ctx, selector)
	if err != nil {
		return err
	}
	query := m.data.enterpriseClient.MemberGroupClosure.Update().Where(predicates...)

	if fields.Depth != nil {
		query.SetDepth(*fields.Depth)
	}
	if fields.AncestorGroupID != nil {
		ancestorUUID, err := uuid.Parse(*fields.AncestorGroupID)
		if err != nil {
			return err
		}
		query.SetAncestorGroupID(ancestorUUID)
	}
	if fields.DescendantGroupID != nil {
		descendantUUID, err := uuid.Parse(*fields.DescendantGroupID)
		if err != nil {
			return err
		}
		query.SetDescendantGroupID(descendantUUID)
	}
	_, err = query.Save(ctx)
	if err != nil {
		return err
	}
	return nil
}

func (m *memberGroupClosureRepo) FindAllAncestors(ctx context.Context, id string) ([]*biz.MemberGroup, error) {
	groupUUID, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}

	closures, err := m.data.enterpriseClient.MemberGroupClosure.Query().
		Where(membergroupclosure.DescendantGroupID(groupUUID)).
		All(ctx)
	if err != nil {
		return nil, err
	}

	groups := make([]*biz.MemberGroup, 0, len(closures))
	for _, closure := range closures {
		group, err := m.data.enterpriseClient.MemberGroup.Get(ctx, closure.AncestorGroupID)
		if err != nil {
			return nil, err
		}
		groups = append(groups, &biz.MemberGroup{
			ID:   group.ID.String(),
			Name: group.Name,
		})
	}
	return groups, nil
}

func (m *memberGroupClosureRepo) FindAllDescendants(ctx context.Context, id string) ([]*biz.MemberGroup, error) {
	groupUUID, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}

	closures, err := m.data.enterpriseClient.MemberGroupClosure.Query().
		Where(membergroupclosure.AncestorGroupID(groupUUID)).
		All(ctx)
	if err != nil {
		return nil, err
	}

	groups := make([]*biz.MemberGroup, 0, len(closures))
	for _, closure := range closures {
		group, err := m.data.enterpriseClient.MemberGroup.Get(ctx, closure.DescendantGroupID)
		if err != nil {
			return nil, err
		}
		groups = append(groups, &biz.MemberGroup{
			ID:   group.ID.String(),
			Name: group.Name,
		})
	}
	return groups, nil
}

func (m *memberGroupClosureRepo) FindParent(ctx context.Context, id string) (*biz.MemberGroup, error) {
	groupUUID, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}

	closure, err := m.data.enterpriseClient.MemberGroupClosure.Query().
		Where(membergroupclosure.DescendantGroupID(groupUUID)).
		Where(membergroupclosure.Depth(1)).
		Only(ctx)
	if err != nil {
		return nil, err
	}

	group, err := m.data.enterpriseClient.MemberGroup.Get(ctx, closure.AncestorGroupID)
	if err != nil {
		return nil, err
	}
	return &biz.MemberGroup{
		ID:   group.ID.String(),
		Name: group.Name,
	}, nil
}

func (m *memberGroupClosureRepo) FindChildren(ctx context.Context, id string) ([]*biz.MemberGroup, error) {
	groupUUID, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}

	closures, err := m.data.enterpriseClient.MemberGroupClosure.Query().
		Where(membergroupclosure.AncestorGroupID(groupUUID)).
		Where(membergroupclosure.Depth(1)).
		All(ctx)
	if err != nil {
		return nil, err
	}

	groups := make([]*biz.MemberGroup, 0, len(closures))
	for _, closure := range closures {
		group, err := m.data.enterpriseClient.MemberGroup.Get(ctx, closure.DescendantGroupID)
		if err != nil {
			return nil, err
		}
		groups = append(groups, &biz.MemberGroup{
			ID:   group.ID.String(),
			Name: group.Name,
		})
	}
	return groups, nil
}

func (m *memberGroupClosureRepo) GetRootGroups(ctx context.Context) ([]*biz.MemberGroup, error) {
	query := m.data.enterpriseClient.MemberGroup.Query().
		Where(func(s *sql.Selector) {
			t := sql.Table(membergroupclosure.Table)
			s.Where(
				sql.NotExists(
					sql.Select().
						From(t).
						Where(sql.And(
							sql.ColumnsEQ(
								t.C(membergroupclosure.FieldDescendantGroupID),
								s.C(membergroup.FieldID),
							),
							sql.ColumnsNEQ(
								t.C(membergroupclosure.FieldAncestorGroupID),
								s.C(membergroup.FieldID),
							),
						)).Select(t.C(membergroupclosure.FieldID)),
				),
			)
		}).
		Order(enterprise_ent.Asc(membergroup.FieldSortOrder))
	groups, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	rootGroups := make([]*biz.MemberGroup, len(groups))
	for i, group := range groups {
		rootGroups[i] = &biz.MemberGroup{
			ID:   group.ID.String(),
			Name: group.Name,
		}
	}
	return rootGroups, nil
}
