package data

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entchatmessage "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/chatmessage"
	entconversation "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/conversation"
	entconversationvariable "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/conversationvariable"
)

func TestEnvironmentDeletionRepoPurgeRemovesChatRows(t *testing.T) {
	client, repo, environmentID := newEnvironmentDeletionFixture(t, appdeploy.EnvironmentStatusDeleting)
	target := seedChatRows(t, client, biz.DeploymentRef{
		TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environmentID,
	})
	foreign := seedChatRows(t, client, biz.DeploymentRef{
		TenantID: target.TenantID, AppID: target.AppID, EnvironmentID: uuid.New(),
	})

	purge := func() error {
		return basedata.WithTx(t.Context(), repo, func(ctx context.Context, txDeletion biz.EnvironmentDeletionTxRepo) error {
			return txDeletion.PurgeDeletingEnvironment(ctx, biz.PurgeDeletingEnvironmentCmd{
				EnvironmentID: environmentID,
				FinalizedAt:   time.Now().UTC(),
			})
		})
	}
	require.NoError(t, purge())
	requireChatRows(t, client, target, false)
	requireChatRows(t, client, foreign, true)
	require.NoError(t, purge())
}

func TestDeletionCleanupRepoRemovesChatRows(t *testing.T) {
	tests := map[string]struct {
		deleteScoped func(context.Context, biz.DeletionCleanupTxRepo, biz.DeploymentRef) error
		foreignRef   func(biz.DeploymentRef) biz.DeploymentRef
	}{
		"by app": {
			deleteScoped: func(ctx context.Context, tx biz.DeletionCleanupTxRepo, ref biz.DeploymentRef) error {
				return tx.DeleteByApp(ctx, ref.TenantID, ref.AppID)
			},
			foreignRef: func(ref biz.DeploymentRef) biz.DeploymentRef {
				return biz.DeploymentRef{TenantID: ref.TenantID, AppID: uuid.New(), EnvironmentID: ref.EnvironmentID}
			},
		},
		"by tenant": {
			deleteScoped: func(ctx context.Context, tx biz.DeletionCleanupTxRepo, ref biz.DeploymentRef) error {
				return tx.DeleteByTenant(ctx, ref.TenantID)
			},
			foreignRef: func(ref biz.DeploymentRef) biz.DeploymentRef {
				return biz.DeploymentRef{TenantID: uuid.New(), AppID: ref.AppID, EnvironmentID: ref.EnvironmentID}
			},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			d, _ := newTestData(t)
			client := (*enterprise_ent.Client)(d.EnterpriseClient())
			repo := NewDeletionCleanupRepo(d.EnterpriseClient())
			ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
			target := seedChatRows(t, client, ref)
			foreign := seedChatRows(t, client, test.foreignRef(ref))

			cleanup := func() error {
				return basedata.WithTx(t.Context(), repo, func(ctx context.Context, txCleanup biz.DeletionCleanupTxRepo) error {
					return test.deleteScoped(ctx, txCleanup, ref)
				})
			}
			require.NoError(t, cleanup())
			requireChatRows(t, client, target, false)
			requireChatRows(t, client, foreign, true)
			require.NoError(t, cleanup())
		})
	}
}

func seedChatRows(t *testing.T, client *enterprise_ent.Client, ref biz.DeploymentRef) biz.DeploymentRef {
	t.Helper()
	now := persistedTime(time.Now())
	conversation := newTestConversation(ref, "end-user-"+uuid.NewString(), now)
	require.NoError(t, (&conversationRepo{client: client}).Create(t.Context(), conversation))
	require.NoError(t, (&chatMessageRepo{client: client}).Create(
		t.Context(),
		newTestChatMessage(ref, conversation.ID, now),
	))
	require.NoError(t, (&conversationVariableRepo{client: client}).Upsert(
		t.Context(),
		[]*biz.ConversationVariable{newTestConversationVariable(ref, conversation.ID, "topic", now)},
	))
	return ref
}

func requireChatRows(t *testing.T, client *enterprise_ent.Client, ref biz.DeploymentRef, want bool) {
	t.Helper()
	require.Equal(t, want, client.Conversation.Query().
		Where(entconversation.TenantID(ref.TenantID), entconversation.AppID(ref.AppID),
			entconversation.EnvironmentID(ref.EnvironmentID)).
		ExistX(t.Context()))
	require.Equal(t, want, client.ChatMessage.Query().
		Where(entchatmessage.TenantID(ref.TenantID), entchatmessage.AppID(ref.AppID),
			entchatmessage.EnvironmentID(ref.EnvironmentID)).
		ExistX(t.Context()))
	require.Equal(t, want, client.ConversationVariable.Query().
		Where(entconversationvariable.TenantID(ref.TenantID), entconversationvariable.AppID(ref.AppID),
			entconversationvariable.EnvironmentID(ref.EnvironmentID)).
		ExistX(t.Context()))
}
