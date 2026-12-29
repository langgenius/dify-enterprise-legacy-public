package data

import (
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func newTestConversation(ref biz.DeploymentRef, fromEndUserID string, now time.Time) *biz.Conversation {
	return &biz.Conversation{
		ID:              uuid.New(),
		TenantID:        ref.TenantID,
		AppID:           ref.AppID,
		EnvironmentID:   ref.EnvironmentID,
		DeploymentID:    uuid.New(),
		Name:            "first question truncated",
		Introduction:    "welcome",
		Inputs:          map[string]any{"topic": "billing"},
		FromEndUserID:   fromEndUserID,
		FromSubjectType: "webapp_public",
		FromChannel:     "web_app",
		DialogueCount:   0,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

func TestConversationRepo_CreateAndGetRoundTrip(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	conversation := newTestConversation(ref, "end-user-1", persistedTime(time.Now()))

	require.NoError(t, repo.Create(t.Context(), conversation))

	got, err := repo.Get(t.Context(), ref, conversation.ID)
	require.NoError(t, err)
	require.Equal(t, conversation, got)
}

func TestConversationRepo_CreateDefaultsNilInputsToEmptyObject(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	conversation := newTestConversation(ref, "end-user-1", persistedTime(time.Now()))
	conversation.Inputs = nil

	require.NoError(t, repo.Create(t.Context(), conversation))

	got, err := repo.Get(t.Context(), ref, conversation.ID)
	require.NoError(t, err)
	require.Equal(t, map[string]any{}, got.Inputs)
}

func TestConversationRepo_CreateRejectsMissingDeploymentID(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	conversation := newTestConversation(ref, "end-user-1", persistedTime(time.Now()))
	conversation.DeploymentID = uuid.Nil

	err := repo.Create(t.Context(), conversation)
	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

func TestConversationRepo_GetEnforcesTenantScope(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	conversation := newTestConversation(ref, "end-user-1", persistedTime(time.Now()))
	require.NoError(t, repo.Create(t.Context(), conversation))

	wrongTenant := biz.DeploymentRef{TenantID: uuid.New(), AppID: ref.AppID, EnvironmentID: ref.EnvironmentID}
	_, err := repo.Get(t.Context(), wrongTenant, conversation.ID)
	require.ErrorIs(t, err, biz.ErrConversationNotFound)
}

func TestConversationRepo_ListOrdersNewestFirstAndPaginates(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	base := persistedTime(time.Now())

	ids := make([]uuid.UUID, 3)
	for i := range 3 {
		c := newTestConversation(ref, "end-user-1", base.Add(time.Duration(i)*time.Minute))
		require.NoError(t, repo.Create(t.Context(), c))
		ids[i] = c.ID
	}
	// ids[2] is newest (base+2m); ids[0] is oldest.

	page1, err := repo.List(t.Context(), biz.ConversationListQuery{Ref: ref, FromEndUserID: "end-user-1", FromSubjectType: "webapp_public", Limit: 2})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{ids[2], ids[1]}, conversationIDs(page1))

	last := page1[len(page1)-1].ID
	page2, err := repo.List(t.Context(), biz.ConversationListQuery{Ref: ref, FromEndUserID: "end-user-1", FromSubjectType: "webapp_public", Before: &last, Limit: 2})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{ids[0]}, conversationIDs(page2))
}

func TestConversationRepo_ListTieBreaksOnIDWhenUpdatedAtMatches(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	tie := persistedTime(time.Now())

	a := newTestConversation(ref, "end-user-1", tie)
	b := newTestConversation(ref, "end-user-1", tie)
	if b.ID.String() < a.ID.String() {
		a, b = b, a
	}
	require.NoError(t, repo.Create(t.Context(), a))
	require.NoError(t, repo.Create(t.Context(), b))

	rows, err := repo.List(t.Context(), biz.ConversationListQuery{Ref: ref, FromEndUserID: "end-user-1", FromSubjectType: "webapp_public", Limit: 10})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{b.ID, a.ID}, conversationIDs(rows))
}

func TestConversationRepo_ListSupportsServiceAPISortOptions(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	base := persistedTime(time.Now())

	first := newTestConversation(ref, "end-user-1", base)
	second := newTestConversation(ref, "end-user-1", base.Add(time.Minute))
	first.CreatedAt = base.Add(2 * time.Minute)
	second.CreatedAt = base
	require.NoError(t, repo.Create(t.Context(), first))
	require.NoError(t, repo.Create(t.Context(), second))

	tests := map[string]struct {
		sortBy biz.ConversationSortBy
		want   []uuid.UUID
	}{
		"created ascending":  {sortBy: biz.ConversationSortCreatedAtAsc, want: []uuid.UUID{second.ID, first.ID}},
		"created descending": {sortBy: biz.ConversationSortCreatedAtDesc, want: []uuid.UUID{first.ID, second.ID}},
		"updated ascending":  {sortBy: biz.ConversationSortUpdatedAtAsc, want: []uuid.UUID{first.ID, second.ID}},
		"updated descending": {sortBy: biz.ConversationSortUpdatedAtDesc, want: []uuid.UUID{second.ID, first.ID}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rows, err := repo.List(t.Context(), biz.ConversationListQuery{
				Ref: ref, FromEndUserID: "end-user-1", FromSubjectType: "webapp_public", SortBy: tt.sortBy, Limit: 10,
			})
			require.NoError(t, err)
			require.Equal(t, tt.want, conversationIDs(rows))
		})
	}
}

func TestConversationRepo_ListRejectsCursorOwnedByAnotherSubject(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	now := persistedTime(time.Now())
	mine := newTestConversation(ref, "end-user-1", now)
	other := newTestConversation(ref, "someone-else", now.Add(time.Minute))
	require.NoError(t, repo.Create(t.Context(), mine))
	require.NoError(t, repo.Create(t.Context(), other))

	_, err := repo.List(t.Context(), biz.ConversationListQuery{
		Ref: ref, FromEndUserID: "end-user-1", FromSubjectType: "webapp_public", Before: &other.ID, Limit: 10,
	})
	require.ErrorIs(t, err, biz.ErrConversationNotFound)
}

func TestConversationRepo_ListExcludesOtherEndUsersAndSoftDeleted(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	now := persistedTime(time.Now())

	mine := newTestConversation(ref, "end-user-1", now)
	require.NoError(t, repo.Create(t.Context(), mine))

	other := newTestConversation(ref, "someone-else", now.Add(time.Minute))
	require.NoError(t, repo.Create(t.Context(), other))

	deleted := newTestConversation(ref, "end-user-1", now.Add(2*time.Minute))
	require.NoError(t, repo.Create(t.Context(), deleted))
	require.NoError(t, repo.SoftDelete(t.Context(), ref, deleted.ID, now.Add(3*time.Minute)))

	rows, err := repo.List(t.Context(), biz.ConversationListQuery{Ref: ref, FromEndUserID: "end-user-1", FromSubjectType: "webapp_public", Limit: 10})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{mine.ID}, conversationIDs(rows))
}

func TestConversationRepo_Rename(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	now := persistedTime(time.Now())
	conversation := newTestConversation(ref, "end-user-1", now)
	require.NoError(t, repo.Create(t.Context(), conversation))

	renamedAt := persistedTime(now.Add(time.Minute))
	require.NoError(t, repo.Rename(t.Context(), ref, conversation.ID, "new name", renamedAt))

	got, err := repo.Get(t.Context(), ref, conversation.ID)
	require.NoError(t, err)
	require.Equal(t, "new name", got.Name)
	require.Equal(t, renamedAt, got.UpdatedAt)
}

func TestConversationRepo_RenameEnforcesTenantScope(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	now := persistedTime(time.Now())
	conversation := newTestConversation(ref, "end-user-1", now)
	require.NoError(t, repo.Create(t.Context(), conversation))

	wrongTenant := biz.DeploymentRef{TenantID: uuid.New(), AppID: ref.AppID, EnvironmentID: ref.EnvironmentID}
	err := repo.Rename(t.Context(), wrongTenant, conversation.ID, "nope", now.Add(time.Minute))
	require.ErrorIs(t, err, biz.ErrConversationNotFound)
}

func TestConversationRepo_SoftDeleteEnforcesTenantScope(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	now := persistedTime(time.Now())
	conversation := newTestConversation(ref, "end-user-1", now)
	require.NoError(t, repo.Create(t.Context(), conversation))

	wrongTenant := biz.DeploymentRef{TenantID: uuid.New(), AppID: ref.AppID, EnvironmentID: ref.EnvironmentID}
	err := repo.SoftDelete(t.Context(), wrongTenant, conversation.ID, now.Add(time.Minute))
	require.ErrorIs(t, err, biz.ErrConversationNotFound)
}

func TestConversationRepo_TouchDialogueIncrementsAtomicallyUnderConcurrency(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	conversation := newTestConversation(ref, "end-user-1", persistedTime(time.Now()))
	require.NoError(t, repo.Create(t.Context(), conversation))

	const racers = 8
	start := make(chan struct{})
	results := make(chan error, racers)
	var wg sync.WaitGroup
	for range racers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results <- repo.TouchDialogue(t.Context(), conversation.ID, time.Now().UTC())
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	for err := range results {
		require.NoError(t, err)
	}

	got, err := repo.Get(t.Context(), ref, conversation.ID)
	require.NoError(t, err)
	require.Equal(t, int64(racers), got.DialogueCount)
}

func TestConversationRepo_TouchDialogueNotFound(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationRepo(d.EnterpriseClient())
	err := repo.TouchDialogue(t.Context(), uuid.New(), time.Now().UTC())
	require.ErrorIs(t, err, biz.ErrConversationNotFound)
}

func conversationIDs(rows []*biz.Conversation) []uuid.UUID {
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	return ids
}
