package data

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entpin "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/pinnedconversation"
)

func TestConversationPinRepo_ListsPinsNewestFirstAndExcludesThemFromRecent(t *testing.T) {
	d, _ := newTestData(t)
	conversations := NewConversationRepo(d.EnterpriseClient())
	pins := NewConversationPinRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	now := persistedTime(time.Now())
	older := newTestConversation(ref, "end-user-1", now)
	newer := newTestConversation(ref, "end-user-1", now.Add(time.Minute))
	recent := newTestConversation(ref, "end-user-1", now.Add(2*time.Minute))
	for _, conversation := range []*biz.Conversation{older, newer, recent} {
		require.NoError(t, conversations.Create(t.Context(), conversation))
	}
	require.NoError(t, pins.Pin(t.Context(), newTestConversationPin(older, now)))
	require.NoError(t, pins.Pin(t.Context(), newTestConversationPin(newer, now.Add(time.Minute))))

	pinned, err := pins.ListConversations(t.Context(), biz.ConversationPinListQuery{
		Ref: ref, FromEndUserID: "end-user-1", FromSubjectType: "webapp_public", Limit: 10,
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{newer.ID, older.ID}, conversationIDs(pinned))

	rows, err := conversations.List(t.Context(), biz.ConversationListQuery{
		Ref: ref, FromEndUserID: "end-user-1", FromSubjectType: "webapp_public", ExcludePinned: true, Limit: 10,
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{recent.ID}, conversationIDs(rows))
}

func TestConversationPinRepo_PinAndUnpinAreIdempotentPerSubject(t *testing.T) {
	d, _ := newTestData(t)
	conversations := NewConversationRepo(d.EnterpriseClient())
	pins := NewConversationPinRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	conversation := newTestConversation(ref, "same-id", persistedTime(time.Now()))
	require.NoError(t, conversations.Create(t.Context(), conversation))
	pin := newTestConversationPin(conversation, conversation.CreatedAt)

	require.NoError(t, pins.Pin(t.Context(), pin))
	pin.ID = uuid.New()
	require.NoError(t, pins.Pin(t.Context(), pin))
	client := (*enterprise_ent.Client)(d.EnterpriseClient())
	count, err := client.PinnedConversation.Query().
		Where(entpin.ConversationID(conversation.ID)).
		Count(t.Context())
	require.NoError(t, err)
	require.Equal(t, 1, count)

	require.NoError(t, pins.Unpin(t.Context(), pin))
	require.NoError(t, pins.Unpin(t.Context(), pin))
	count, err = client.PinnedConversation.Query().
		Where(entpin.ConversationID(conversation.ID)).
		Count(t.Context())
	require.NoError(t, err)
	require.Zero(t, count)
}

func TestConversationPinRepo_RecentExclusionIsSubjectScoped(t *testing.T) {
	d, _ := newTestData(t)
	conversations := NewConversationRepo(d.EnterpriseClient())
	pins := NewConversationPinRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	conversation := newTestConversation(ref, "same-id", persistedTime(time.Now()))
	require.NoError(t, conversations.Create(t.Context(), conversation))
	pin := newTestConversationPin(conversation, conversation.CreatedAt)
	pin.FromSubjectType = "webapp_internal"
	require.NoError(t, pins.Pin(t.Context(), pin))

	rows, err := conversations.List(t.Context(), biz.ConversationListQuery{
		Ref: ref, FromEndUserID: "same-id", FromSubjectType: "webapp_public", ExcludePinned: true, Limit: 10,
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{conversation.ID}, conversationIDs(rows))
}

func newTestConversationPin(conversation *biz.Conversation, createdAt time.Time) *biz.ConversationPin {
	return &biz.ConversationPin{
		ID:              uuid.New(),
		TenantID:        conversation.TenantID,
		AppID:           conversation.AppID,
		EnvironmentID:   conversation.EnvironmentID,
		ConversationID:  conversation.ID,
		FromEndUserID:   conversation.FromEndUserID,
		FromSubjectType: conversation.FromSubjectType,
		CreatedAt:       createdAt,
	}
}
