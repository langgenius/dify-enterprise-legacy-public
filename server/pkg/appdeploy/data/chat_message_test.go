package data

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func newTestChatMessage(ref biz.DeploymentRef, conversationID uuid.UUID, now time.Time) *biz.ChatMessage {
	return &biz.ChatMessage{
		ID:              uuid.New(),
		ConversationID:  conversationID,
		TenantID:        ref.TenantID,
		AppID:           ref.AppID,
		EnvironmentID:   ref.EnvironmentID,
		ParentMessageID: &uuid.Nil,
		DialogueCount:   1,
		Query:           "how do I reset my password",
		Inputs:          map[string]any{"locale": "en"},
		TaskID:          "task-" + uuid.NewString(),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

func TestChatMessageRepo_CreateAndGetRoundTrip(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewChatMessageRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	message := newTestChatMessage(ref, uuid.New(), persistedTime(time.Now()))

	require.NoError(t, repo.Create(t.Context(), message))

	got, err := repo.Get(t.Context(), ref, message.ID)
	require.NoError(t, err)
	message.Status = biz.ChatMessageStatusCreated
	message.Answer = ""
	message.TotalTokens = 0
	require.Equal(t, message, got)
}

func TestChatMessageRepo_CreateLeavesOptionalJSONColumnsNil(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewChatMessageRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	message := newTestChatMessage(ref, uuid.New(), persistedTime(time.Now()))

	require.NoError(t, repo.Create(t.Context(), message))

	got, err := repo.Get(t.Context(), ref, message.ID)
	require.NoError(t, err)
	require.Nil(t, got.Usage)
	require.Nil(t, got.MessageMetadata)
	require.Nil(t, got.Files, "an unset files column must round-trip to nil, not an empty slice")
}

func TestChatMessageRepo_GetEnforcesTenantScope(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewChatMessageRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	message := newTestChatMessage(ref, uuid.New(), persistedTime(time.Now()))
	require.NoError(t, repo.Create(t.Context(), message))

	wrongTenant := biz.DeploymentRef{TenantID: uuid.New(), AppID: ref.AppID, EnvironmentID: ref.EnvironmentID}
	_, err := repo.Get(t.Context(), wrongTenant, message.ID)
	require.ErrorIs(t, err, biz.ErrChatMessageNotFound)
}

func TestChatMessageRepo_CommitBackfillsTerminalFieldsOnly(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewChatMessageRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	created := persistedTime(time.Now())
	message := newTestChatMessage(ref, uuid.New(), created)
	require.NoError(t, repo.Create(t.Context(), message))

	committedAt := persistedTime(created.Add(2 * time.Second))
	files := []biz.ChatMessageFile{
		{FileID: uuid.New(), Kind: "upload", Name: "screenshot.png", Size: 1024, MIMEType: "image/png", Extension: "png", BelongsTo: "user"},
		{FileID: uuid.New(), Kind: "tool", Name: "report.pdf", Size: 2048, MIMEType: "application/pdf", Extension: "pdf", BelongsTo: "assistant"},
	}
	err := repo.Commit(t.Context(), biz.ChatMessageCommitCmd{
		ID:              message.ID,
		Status:          biz.ChatMessageStatusNormal,
		Answer:          "here is how you reset it",
		TotalTokens:     42,
		Usage:           map[string]any{"prompt_tokens": float64(30), "completion_tokens": float64(12)},
		MessageMetadata: map[string]any{"retriever_resources": []any{}},
		Files:           files,
		UpdatedAt:       committedAt,
	})
	require.NoError(t, err)

	got, err := repo.Get(t.Context(), ref, message.ID)
	require.NoError(t, err)

	// Fields set once at Create must be untouched by Commit.
	require.Equal(t, message.Query, got.Query)
	require.Equal(t, message.Inputs, got.Inputs)
	require.Equal(t, message.TaskID, got.TaskID)
	require.Equal(t, message.CreatedAt, got.CreatedAt)
	require.Equal(t, message.ConversationID, got.ConversationID)

	// Terminal fields backfilled by Commit.
	require.Equal(t, biz.ChatMessageStatusNormal, got.Status)
	require.Equal(t, "here is how you reset it", got.Answer)
	require.Nil(t, got.Error)
	require.Equal(t, int64(42), got.TotalTokens)
	require.Equal(t, map[string]any{"prompt_tokens": float64(30), "completion_tokens": float64(12)}, got.Usage)
	require.Equal(t, map[string]any{"retriever_resources": []any{}}, got.MessageMetadata)
	require.Equal(t, files, got.Files)
	require.Equal(t, committedAt, got.UpdatedAt)
}

func TestChatMessageRepo_CommitStoresError(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewChatMessageRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	message := newTestChatMessage(ref, uuid.New(), persistedTime(time.Now()))
	require.NoError(t, repo.Create(t.Context(), message))

	errMsg := "graphon run failed"
	require.NoError(t, repo.Commit(t.Context(), biz.ChatMessageCommitCmd{
		ID:        message.ID,
		Status:    biz.ChatMessageStatusError,
		Error:     &errMsg,
		UpdatedAt: persistedTime(time.Now()),
	}))

	got, err := repo.Get(t.Context(), ref, message.ID)
	require.NoError(t, err)
	require.Equal(t, biz.ChatMessageStatusError, got.Status)
	require.NotNil(t, got.Error)
	require.Equal(t, errMsg, *got.Error)
}

func TestChatMessageRepo_CommitRejectsSecondCommit(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewChatMessageRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	message := newTestChatMessage(ref, uuid.New(), persistedTime(time.Now()))
	require.NoError(t, repo.Create(t.Context(), message))

	cmd := biz.ChatMessageCommitCmd{ID: message.ID, Status: biz.ChatMessageStatusNormal, Answer: "first", UpdatedAt: persistedTime(time.Now())}
	require.NoError(t, repo.Commit(t.Context(), cmd))

	cmd.Answer = "second"
	err := repo.Commit(t.Context(), cmd)
	require.ErrorIs(t, err, biz.ErrChatMessageAlreadyCommitted)

	got, err := repo.Get(t.Context(), ref, message.ID)
	require.NoError(t, err)
	require.Equal(t, "first", got.Answer, "a rejected second commit must not clobber the first answer")
}

func TestChatMessageRepo_CommitNotFound(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewChatMessageRepo(d.EnterpriseClient())
	err := repo.Commit(t.Context(), biz.ChatMessageCommitCmd{
		ID:        uuid.New(),
		Status:    biz.ChatMessageStatusNormal,
		UpdatedAt: time.Now().UTC(),
	})
	require.ErrorIs(t, err, biz.ErrChatMessageNotFound)
}

func TestChatMessageRepo_ListByConversationOrdersNewestFirstWithCursor(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewChatMessageRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	conversationID := uuid.New()
	base := persistedTime(time.Now())

	ids := make([]uuid.UUID, 3)
	for i := range 3 {
		m := newTestChatMessage(ref, conversationID, base.Add(time.Duration(i)*time.Second))
		require.NoError(t, repo.Create(t.Context(), m))
		ids[i] = m.ID
	}
	// ids[2] is newest.

	page1, err := repo.ListByConversation(t.Context(), conversationID, nil, nil, 2)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{ids[2], ids[1]}, chatMessageIDs(page1))

	last := page1[len(page1)-1].ID
	page2, err := repo.ListByConversation(t.Context(), conversationID, &last, nil, 2)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{ids[0]}, chatMessageIDs(page2))
}

func TestChatMessageRepo_ListByConversationFiltersByStatus(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewChatMessageRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	conversationID := uuid.New()
	base := persistedTime(time.Now())

	created := newTestChatMessage(ref, conversationID, base)
	require.NoError(t, repo.Create(t.Context(), created))

	normal := newTestChatMessage(ref, conversationID, base.Add(time.Second))
	require.NoError(t, repo.Create(t.Context(), normal))
	require.NoError(t, repo.Commit(t.Context(), biz.ChatMessageCommitCmd{
		ID: normal.ID, Status: biz.ChatMessageStatusNormal, Answer: "ok", UpdatedAt: persistedTime(time.Now()),
	}))

	errored := newTestChatMessage(ref, conversationID, base.Add(2*time.Second))
	require.NoError(t, repo.Create(t.Context(), errored))
	errMsg := "boom"
	require.NoError(t, repo.Commit(t.Context(), biz.ChatMessageCommitCmd{
		ID: errored.ID, Status: biz.ChatMessageStatusError, Error: &errMsg, UpdatedAt: persistedTime(time.Now()),
	}))

	rows, err := repo.ListByConversation(t.Context(), conversationID, nil, []string{biz.ChatMessageStatusNormal, biz.ChatMessageStatusStopped}, 10)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{normal.ID}, chatMessageIDs(rows))
	require.NotContains(t, chatMessageIDs(rows), created.ID)
	require.NotContains(t, chatMessageIDs(rows), errored.ID)
}

func TestChatMessageRepo_ListByConversationIsScoped(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewChatMessageRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	now := persistedTime(time.Now())

	inConversation := newTestChatMessage(ref, uuid.New(), now)
	require.NoError(t, repo.Create(t.Context(), inConversation))
	otherConversation := newTestChatMessage(ref, uuid.New(), now)
	require.NoError(t, repo.Create(t.Context(), otherConversation))

	rows, err := repo.ListByConversation(t.Context(), inConversation.ConversationID, nil, nil, 10)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{inConversation.ID}, chatMessageIDs(rows))
}

func TestChatMessageRepo_ListHistoryTurnsMatchesListByConversation(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewChatMessageRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	conversationID := uuid.New()
	base := persistedTime(time.Now())

	queries := []string{"first", "second", "third"}
	ids := make([]uuid.UUID, len(queries))
	for i, query := range queries {
		at := base.Add(time.Duration(i) * time.Second)
		message := newTestChatMessage(ref, conversationID, at)
		message.Query = query
		require.NoError(t, repo.Create(t.Context(), message))
		require.NoError(t, repo.Commit(t.Context(), biz.ChatMessageCommitCmd{
			ID:     message.ID,
			Status: biz.ChatMessageStatusNormal,
			Answer: "answered " + query,
			Files: []biz.ChatMessageFile{
				{FileID: uuid.New(), Kind: "upload", Name: query + ".png", BelongsTo: "user"},
			},
			UpdatedAt: at,
		}))
		ids[i] = message.ID
	}

	turns, err := repo.ListHistoryTurns(t.Context(), conversationID, nil, 2)
	require.NoError(t, err)
	rows, err := repo.ListByConversation(t.Context(), conversationID, nil, nil, 2)
	require.NoError(t, err)
	require.Equal(t, historyTurnsOf(rows), turns)
	require.Equal(t, []string{"third", "second"}, []string{turns[0].Query, turns[1].Query})

	older, err := repo.ListHistoryTurns(t.Context(), conversationID, &ids[1], 2)
	require.NoError(t, err)
	olderRows, err := repo.ListByConversation(t.Context(), conversationID, &ids[1], nil, 2)
	require.NoError(t, err)
	require.Equal(t, historyTurnsOf(olderRows), older)
	require.Len(t, older, 1)
	require.Equal(t, "first", older[0].Query)
	require.Equal(t, "answered first", older[0].Answer)
	require.Equal(t, "first.png", older[0].Files[0].Name)

	_, err = repo.ListHistoryTurns(t.Context(), conversationID, &conversationID, 2)
	require.ErrorIs(t, err, biz.ErrChatMessageNotFound)
}

func historyTurnsOf(rows []*biz.ChatMessage) []biz.ChatHistoryMessage {
	turns := make([]biz.ChatHistoryMessage, len(rows))
	for i, row := range rows {
		turns[i] = biz.ChatHistoryMessage{ID: row.ID, ParentMessageID: row.ParentMessageID, ChatHistoryTurn: biz.ChatHistoryTurn{Query: row.Query, Answer: row.Answer, Files: row.Files}}
	}
	return turns
}

func chatMessageIDs(rows []*biz.ChatMessage) []uuid.UUID {
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	return ids
}
