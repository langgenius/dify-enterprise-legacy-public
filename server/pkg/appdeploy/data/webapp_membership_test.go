package data

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
)

func TestWebAppMembershipReader_IsActiveTenantMember(t *testing.T) {
	d, _ := newTestData(t)
	difyClient := (*dify_ent.Client)(d.DifyClient())
	tenantID := uuid.New()
	accountID := uuid.New()
	require.NoError(t, seedSubjectAccount(t.Context(), difyClient, accountID, "Alice", "alice@example.com", ""))
	_, err := difyClient.Tenant.Create().
		SetID(tenantID).
		SetName("tenant").
		SetEncryptPublicKey("public-key").
		SetCustomConfig("{}").
		Save(t.Context())
	require.NoError(t, err)
	_, err = difyClient.TenantAccountJoin.Create().
		SetTenantID(tenantID).
		SetAccountID(accountID).
		SetInvitedBy(uuid.New()).
		Save(t.Context())
	require.NoError(t, err)

	membership := NewWebAppMembershipReader(d.DifyClient(), d.EnterpriseClient())
	active, err := membership.IsActiveTenantMember(t.Context(), tenantID, accountID)
	require.NoError(t, err)
	require.True(t, active)

	active, err = membership.IsActiveTenantMember(t.Context(), uuid.New(), accountID)
	require.NoError(t, err)
	require.False(t, active)

	require.NoError(t, difyClient.DifyAccount.UpdateOneID(accountID).SetStatus("banned").Exec(t.Context()))
	active, err = membership.IsActiveTenantMember(t.Context(), tenantID, accountID)
	require.NoError(t, err)
	require.False(t, active)
}

func TestWebAppMembershipReader_IsAccountInAnyGroup(t *testing.T) {
	d, _ := newTestData(t)
	enterpriseClient := (*enterprise_ent.Client)(d.EnterpriseClient())
	accountID := uuid.New()
	directGroupID := uuid.New()
	ancestorGroupID := uuid.New()
	descendantGroupID := uuid.New()
	unrelatedGroupID := uuid.New()
	for id, name := range map[uuid.UUID]string{
		directGroupID:     "direct",
		ancestorGroupID:   "ancestor",
		descendantGroupID: "descendant",
		unrelatedGroupID:  "unrelated",
	} {
		require.NoError(t, seedSubjectGroup(t.Context(), enterpriseClient, id, name))
	}
	require.NoError(t, seedGroupJoin(t.Context(), enterpriseClient, directGroupID, accountID))
	require.NoError(t, seedGroupJoin(t.Context(), enterpriseClient, descendantGroupID, accountID))
	_, err := enterpriseClient.MemberGroupClosure.Create().
		SetAncestorGroupID(ancestorGroupID).
		SetDescendantGroupID(descendantGroupID).
		SetDepth(1).
		Save(t.Context())
	require.NoError(t, err)

	membership := NewWebAppMembershipReader(d.DifyClient(), d.EnterpriseClient())
	direct, err := membership.IsAccountInAnyGroup(t.Context(), accountID, []uuid.UUID{directGroupID})
	require.NoError(t, err)
	require.True(t, direct)

	inherited, err := membership.IsAccountInAnyGroup(t.Context(), accountID, []uuid.UUID{ancestorGroupID})
	require.NoError(t, err)
	require.True(t, inherited)

	unrelated, err := membership.IsAccountInAnyGroup(t.Context(), accountID, []uuid.UUID{unrelatedGroupID})
	require.NoError(t, err)
	require.False(t, unrelated)
}
