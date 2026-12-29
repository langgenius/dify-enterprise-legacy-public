package data

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
)

func TestSubjectReaderLookup(t *testing.T) {
	d, logger := newTestData(t)
	ctx := context.Background()
	enterpriseClient := (*enterprise_ent.Client)(d.EnterpriseClient())
	difyClient := (*dify_ent.Client)(d.DifyClient())

	sharedID := uuid.New()
	groupID := uuid.New()
	accountID := sharedID
	require.NoError(t, seedSubjectAccount(ctx, difyClient, accountID, "Alice", "alice@example.com", "avatar.png"))
	require.NoError(t, seedSubjectGroup(ctx, enterpriseClient, groupID, "Platform"))
	require.NoError(t, seedSubjectGroup(ctx, enterpriseClient, sharedID, "Same UUID Group"))
	require.NoError(t, seedGroupJoin(ctx, enterpriseClient, groupID, uuid.New()))
	require.NoError(t, seedGroupJoin(ctx, enterpriseClient, groupID, uuid.New()))

	members := account.NewMemberRepo(d.DifyClient(), d.EnterpriseClient(), common.EnginePostgres, logger)
	reader := NewSubjectRepo(
		d.EnterpriseClient(),
		members,
	)

	refs := []biz.EnvironmentWebAppACLRef{
		{SubjectType: access.SubjectTypeAccount, SubjectID: accountID},
		{SubjectType: access.SubjectTypeGroup, SubjectID: groupID},
		{SubjectType: access.SubjectTypeGroup, SubjectID: sharedID},
		{SubjectType: access.SubjectTypeAccount, SubjectID: accountID},
		{SubjectType: access.SubjectTypeAccount, SubjectID: uuid.New()},
		{SubjectType: access.SubjectTypeGroup, SubjectID: uuid.New()},
	}
	resolved, err := reader.Lookup(ctx, refs)
	require.NoError(t, err)
	require.Len(t, resolved, len(refs))

	require.Equal(t, refs[0].SubjectID, resolved[0].SubjectID)
	require.NotNil(t, resolved[0].Account)
	require.Equal(t, "Alice", resolved[0].Account.Name)
	require.Nil(t, resolved[0].Group)

	require.Equal(t, refs[1].SubjectID, resolved[1].SubjectID)
	require.NotNil(t, resolved[1].Group)
	require.Equal(t, "Platform", resolved[1].Group.Name)
	require.Equal(t, 2, resolved[1].Group.GroupSize)
	require.Nil(t, resolved[1].Account)

	require.NotNil(t, resolved[2].Group)
	require.Equal(t, "Same UUID Group", resolved[2].Group.Name)
	require.False(t, resolved[2].Missing)

	require.Equal(t, refs[3].SubjectID, resolved[3].SubjectID)
	require.NotNil(t, resolved[3].Account)
	require.Equal(t, "Alice", resolved[3].Account.Name)

	require.True(t, resolved[4].Missing)
	require.True(t, resolved[5].Missing)
}

func TestSubjectReaderRejectsInvalidSubjectType(t *testing.T) {
	d, logger := newTestData(t)
	members := account.NewMemberRepo(d.DifyClient(), d.EnterpriseClient(), common.EnginePostgres, logger)
	reader := NewSubjectRepo(d.EnterpriseClient(), members)

	_, err := reader.Lookup(context.Background(), []biz.EnvironmentWebAppACLRef{{
		SubjectType: access.SubjectType("unknown"),
		SubjectID:   uuid.New(),
	}})
	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

func seedSubjectAccount(ctx context.Context, client *dify_ent.Client, id uuid.UUID, name string, email string, avatar string) error {
	now := time.Now().UTC()
	_, err := client.DifyAccount.Create().
		SetID(id).
		SetEmail(email).
		SetName(name).
		SetStatus("active").
		SetPassword("password").
		SetPasswordSalt("salt").
		SetInterfaceLanguage("en-US").
		SetInterfaceTheme("light").
		SetTimezone("UTC").
		SetCreatedAt(now).
		SetLastActiveAt(now).
		SetUpdatedAt(now).
		SetInitializedAt(now).
		SetAvatar(avatar).
		Save(ctx)
	return err
}

func seedSubjectGroup(ctx context.Context, client *enterprise_ent.Client, id uuid.UUID, name string) error {
	_, err := client.MemberGroup.Create().
		SetID(id).
		SetName(name).
		SetSortOrder(1).
		Save(ctx)
	return err
}

func seedGroupJoin(ctx context.Context, client *enterprise_ent.Client, groupID uuid.UUID, accountID uuid.UUID) error {
	_, err := client.MemberGroupJoin.Create().
		SetID(uuid.New()).
		SetMemberGroupID(groupID).
		SetAccountID(accountID).
		Save(ctx)
	return err
}
