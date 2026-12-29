package data

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroupjoin"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

type adminGroupMemberRepo struct {
	data   *Data
	logger *slog.Logger
}

func (a adminGroupMemberRepo) List(ctx context.Context, op biz.ListOption) ([]biz.AdminGroupMember, int, error) {
	query := a.data.enterpriseClient.MemberGroupJoin.Query()
	selector := op.Selector
	if selector != nil {
		if selector.GroupID != "" {
			id, err := uuid.Parse(selector.GroupID)
			if err != nil {
				return nil, 0, err
			}
			query = query.Where(membergroupjoin.MemberGroupIDEQ(id))
		}
	}
	limit := op.ResultPerPage
	page := op.PageNumber
	offset := pagination.CalcOffset(page, limit)
	total, err := query.Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	members, err := query.Offset(offset).
		Limit(int(op.ResultPerPage)).
		Order(enterprise_ent.Desc(membergroupjoin.FieldCreatedAt), enterprise_ent.Asc(membergroupjoin.FieldID)).
		All(ctx)
	if err != nil {
		return nil, 0, err
	}
	var result []biz.AdminGroupMember
	for _, member := range members {
		result = append(result, biz.AdminGroupMember{
			GroupID:  member.MemberGroupID.String(),
			MemberID: member.AccountID.String(),
		})
	}
	return result, total, nil

}

func (a adminGroupMemberRepo) Exists(ctx context.Context, gid string) (bool, error) {
	id, err := uuid.Parse(gid)
	if err != nil {
		return false, err
	}
	return a.data.enterpriseClient.MemberGroupJoin.Query().
		Where(membergroupjoin.MemberGroupIDEQ(id)).
		Exist(ctx)
}

func (a adminGroupMemberRepo) FindByGroupID(ctx context.Context, groupID string) ([]*biz.AdminGroupMember, error) {
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return nil, err
	}
	members, err := a.data.enterpriseClient.MemberGroupJoin.Query().
		Where(membergroupjoin.MemberGroupIDEQ(gid)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	var result []*biz.AdminGroupMember
	for _, member := range members {
		result = append(result, &biz.AdminGroupMember{
			GroupID:  member.MemberGroupID.String(),
			MemberID: member.AccountID.String(),
		})
	}
	return result, nil
}

func (a adminGroupMemberRepo) FindByGroupIDAndMemberID(ctx context.Context, groupID string, memberID string) (*biz.AdminGroupMember, error) {
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return nil, err
	}
	mid, err := uuid.Parse(memberID)
	if err != nil {
		return nil, err
	}
	member, err := a.data.enterpriseClient.MemberGroupJoin.Query().
		Where(
			membergroupjoin.MemberGroupIDEQ(gid),
			membergroupjoin.AccountIDEQ(mid),
		).
		Only(ctx)
	if err != nil {
		return nil, err
	}
	return &biz.AdminGroupMember{
		GroupID:  member.MemberGroupID.String(),
		MemberID: member.AccountID.String(),
	}, nil
}

func (a adminGroupMemberRepo) Add(ctx context.Context, groupID string, memberID string) (biz.AdminGroupMember, error) {
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return biz.AdminGroupMember{}, err
	}
	mid, err := uuid.Parse(memberID)
	if err != nil {
		return biz.AdminGroupMember{}, err
	}
	member, err := a.data.enterpriseClient.MemberGroupJoin.Create().
		SetMemberGroupID(gid).
		SetAccountID(mid).
		Save(ctx)
	if err != nil {
		return biz.AdminGroupMember{}, err
	}
	return biz.AdminGroupMember{
		GroupID:  member.MemberGroupID.String(),
		MemberID: member.AccountID.String(),
	}, nil
}

func (a adminGroupMemberRepo) AddBatch(ctx context.Context, groupID string, memberIDs []string) ([]biz.AdminGroupMember, error) {
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return nil, err
	}

	if len(memberIDs) == 0 {
		return []biz.AdminGroupMember{}, nil
	}

	var result []biz.AdminGroupMember
	var builders []*enterprise_ent.MemberGroupJoinCreate

	// Check existing members and collect only non-existing ones for batch creation
	for _, memberID := range memberIDs {
		mid, err := uuid.Parse(memberID)
		if err != nil {
			return nil, err
		}

		// Check if member already exists
		existing, err := a.data.enterpriseClient.MemberGroupJoin.Query().
			Where(
				membergroupjoin.MemberGroupIDEQ(gid),
				membergroupjoin.AccountIDEQ(mid),
			).
			Only(ctx)

		if err == nil {
			// Member already exists, add to result
			result = append(result, biz.AdminGroupMember{
				GroupID:  existing.MemberGroupID.String(),
				MemberID: existing.AccountID.String(),
			})
		} else if data.IsNotFound(err) {
			// Member doesn't exist, add to builders for batch creation
			builders = append(builders, a.data.enterpriseClient.MemberGroupJoin.Create().
				SetMemberGroupID(gid).
				SetAccountID(mid))
		} else {
			// Other error
			return nil, err
		}
	}

	// Create new members in batch if any
	if len(builders) > 0 {
		members, err := a.data.enterpriseClient.MemberGroupJoin.CreateBulk(builders...).Save(ctx)
		if err != nil {
			return nil, err
		}

		// Add newly created members to result
		for _, member := range members {
			result = append(result, biz.AdminGroupMember{
				GroupID:  member.MemberGroupID.String(),
				MemberID: member.AccountID.String(),
			})
		}
	}

	return result, nil
}

func (a adminGroupMemberRepo) Delete(ctx context.Context, groupID string, memberID string) error {
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return err
	}
	mid, err := uuid.Parse(memberID)
	if err != nil {
		return err
	}
	_, err = a.data.enterpriseClient.MemberGroupJoin.Delete().
		Where(membergroupjoin.AccountIDEQ(mid), membergroupjoin.MemberGroupIDEQ(gid)).
		Exec(ctx)
	return err
}

func (a adminGroupMemberRepo) DeleteByMemberID(ctx context.Context, memberID string) error {
	mid, err := uuid.Parse(memberID)
	if err != nil {
		return err
	}
	_, err = a.data.enterpriseClient.MemberGroupJoin.Delete().
		Where(membergroupjoin.AccountIDEQ(mid)).
		Exec(ctx)
	return err
}

func (a adminGroupMemberRepo) DeleteByGroupID(ctx context.Context, groupID string) error {
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return err
	}
	_, err = a.data.enterpriseClient.MemberGroupJoin.Delete().
		Where(membergroupjoin.MemberGroupIDEQ(gid)).
		Exec(ctx)
	return err
}

func NewAdminGroupMemberRepo(data *Data, logger *slog.Logger) biz.AdminGroupMemberRepo {
	return &adminGroupMemberRepo{
		data:   data,
		logger: logger,
	}
}
