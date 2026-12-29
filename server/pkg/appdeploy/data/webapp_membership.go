package data

import (
	"context"
	"fmt"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyaccount"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenantaccountjoin"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroupclosure"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroupjoin"
)

type webAppMembershipReader struct {
	difyClient       *dify_ent.Client
	enterpriseClient *enterprise_ent.Client
}

func NewWebAppMembershipReader(
	difyClient basedata.DifyClient,
	enterpriseClient basedata.EnterpriseClient,
) biz.WebAppMembershipReader {
	return &webAppMembershipReader{
		difyClient:       (*dify_ent.Client)(difyClient),
		enterpriseClient: (*enterprise_ent.Client)(enterpriseClient),
	}
}

func (r *webAppMembershipReader) IsActiveTenantMember(
	ctx context.Context,
	tenantID uuid.UUID,
	accountID uuid.UUID,
) (bool, error) {
	exists, err := r.difyClient.DifyAccount.Query().
		Where(
			difyaccount.ID(accountID),
			difyaccount.Status(account.MemberStatusActive.String()),
			difyaccount.HasTenantAccountJoinsWith(tenantaccountjoin.TenantID(tenantID)),
		).
		Exist(ctx)
	if err != nil {
		return false, fmt.Errorf("check active tenant member: %w", err)
	}
	return exists, nil
}

func (r *webAppMembershipReader) IsAccountInAnyGroup(
	ctx context.Context,
	accountID uuid.UUID,
	groupIDs []uuid.UUID,
) (bool, error) {
	if len(groupIDs) == 0 {
		return false, nil
	}

	direct, err := r.enterpriseClient.MemberGroupJoin.Query().
		Where(
			membergroupjoin.AccountID(accountID),
			membergroupjoin.MemberGroupIDIn(groupIDs...),
		).
		Exist(ctx)
	if err != nil {
		return false, fmt.Errorf("check direct webapp group membership: %w", err)
	}
	if direct {
		return true, nil
	}

	exists, err := r.enterpriseClient.MemberGroupClosure.Query().
		Where(
			membergroupclosure.AncestorGroupIDIn(groupIDs...),
			func(selector *sql.Selector) {
				joins := sql.Table(membergroupjoin.Table)
				selector.Where(sql.Exists(
					sql.Select(joins.C(membergroupjoin.FieldID)).
						From(joins).
						Where(sql.And(
							sql.ColumnsEQ(
								joins.C(membergroupjoin.FieldMemberGroupID),
								selector.C(membergroupclosure.FieldDescendantGroupID),
							),
							sql.EQ(joins.C(membergroupjoin.FieldAccountID), accountID),
						)),
				))
			},
		).
		Exist(ctx)
	if err != nil {
		return false, fmt.Errorf("check inherited webapp group membership: %w", err)
	}
	return exists, nil
}
