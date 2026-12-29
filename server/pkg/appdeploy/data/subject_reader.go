package data

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroup"
)

var _ biz.SubjectRepo = (*subjectRepo)(nil)

type subjectRepo struct {
	enterpriseClient *enterprise_ent.Client
	members          account.MemberRepo
}

type subjectRefsByType struct {
	groupIDs   []uuid.UUID
	accountIDs []uuid.UUID
}

func NewSubjectRepo(
	enterpriseClient basedata.EnterpriseClient,
	members account.MemberRepo,
) *subjectRepo {
	return &subjectRepo{
		enterpriseClient: (*enterprise_ent.Client)(enterpriseClient),
		members:          members,
	}
}

func (r *subjectRepo) Lookup(ctx context.Context, refs []biz.EnvironmentWebAppACLRef) ([]biz.ResolvedSubject, error) {
	if len(refs) == 0 {
		return []biz.ResolvedSubject{}, nil
	}
	byType, err := splitSubjectRefs(refs)
	if err != nil {
		return nil, err
	}
	groupsByID, err := r.fetchGroups(ctx, byType.groupIDs)
	if err != nil {
		return nil, err
	}
	accountsByID, err := r.fetchAccounts(ctx, byType.accountIDs)
	if err != nil {
		return nil, err
	}
	return assembleResolvedSubjects(refs, groupsByID, accountsByID), nil
}

func splitSubjectRefs(refs []biz.EnvironmentWebAppACLRef) (subjectRefsByType, error) {
	out := subjectRefsByType{
		groupIDs:   make([]uuid.UUID, 0, len(refs)),
		accountIDs: make([]uuid.UUID, 0, len(refs)),
	}
	for _, ref := range refs {
		switch ref.SubjectType {
		case access.SubjectTypeGroup:
			out.groupIDs = append(out.groupIDs, ref.SubjectID)
		case access.SubjectTypeAccount:
			out.accountIDs = append(out.accountIDs, ref.SubjectID)
		default:
			return subjectRefsByType{}, biz.ErrInvalidArgument
		}
	}
	return out, nil
}

func (r *subjectRepo) fetchGroups(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*biz.SubjectGroup, error) {
	groupsByID := map[uuid.UUID]*biz.SubjectGroup{}
	if len(ids) == 0 {
		return groupsByID, nil
	}
	uniqueIDs := uniqueUUIDs(ids)
	groups, err := r.enterpriseClient.MemberGroup.Query().
		Where(membergroup.IDIn(uniqueIDs...)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list subject groups: %w", err)
	}
	groupIDStrs := make([]string, 0, len(uniqueIDs))
	for _, id := range uniqueIDs {
		groupIDStrs = append(groupIDStrs, id.String())
	}
	groupSizes, err := r.members.CountMembersByGroupIDs(ctx, groupIDStrs)
	if err != nil {
		return nil, fmt.Errorf("count subject group members: %w", err)
	}
	for _, group := range groups {
		groupsByID[group.ID] = &biz.SubjectGroup{
			ID:        group.ID,
			Name:      group.Name,
			GroupSize: groupSizes[group.ID.String()],
		}
	}
	return groupsByID, nil
}

func (r *subjectRepo) fetchAccounts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*biz.SubjectAccount, error) {
	accountsByID := map[uuid.UUID]*biz.SubjectAccount{}
	if len(ids) == 0 {
		return accountsByID, nil
	}
	idStrs := make([]string, 0, len(ids))
	for _, id := range ids {
		idStrs = append(idStrs, id.String())
	}
	accounts, err := r.members.FindAccountDataByIDs(ctx, idStrs)
	if err != nil {
		return nil, fmt.Errorf("list subject accounts: %w", err)
	}
	for _, ad := range accounts {
		id, err := uuid.Parse(ad.ID)
		if err != nil {
			return nil, fmt.Errorf("parse subject account id: %w", err)
		}
		accountsByID[id] = &biz.SubjectAccount{
			ID:     id,
			Name:   ad.Name,
			Email:  ad.Email,
			Avatar: ad.Avatar,
		}
	}
	return accountsByID, nil
}

func assembleResolvedSubjects(
	refs []biz.EnvironmentWebAppACLRef,
	groupsByID map[uuid.UUID]*biz.SubjectGroup,
	accountsByID map[uuid.UUID]*biz.SubjectAccount,
) []biz.ResolvedSubject {
	out := make([]biz.ResolvedSubject, 0, len(refs))
	for _, ref := range refs {
		subject := biz.ResolvedSubject{SubjectType: ref.SubjectType, SubjectID: ref.SubjectID}
		switch ref.SubjectType {
		case access.SubjectTypeGroup:
			if group := groupsByID[ref.SubjectID]; group != nil {
				subject.Group = group
			} else {
				subject.Missing = true
			}
		case access.SubjectTypeAccount:
			if accountData := accountsByID[ref.SubjectID]; accountData != nil {
				subject.Account = accountData
			} else {
				subject.Missing = true
			}
		}
		out = append(out, subject)
	}
	return out
}
