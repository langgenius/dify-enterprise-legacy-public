package biz_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestChatThreads_SelectTheParentBranchAndPreserveRetryCount(t *testing.T) {
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, &recordingFileGrantRepo{grant: mintedFileGrant()})
	var conversationID *uuid.UUID
	begin := func(query string, parent *uuid.UUID, task string) (*biz.RunAdmission, biz.BeginRunCmd) {
		cmd := webAppBeginRun(deployment, revision)
		cmd.Chat = &biz.BeginChatTurnCmd{ConversationID: conversationID, ParentMessageID: parent, Query: query, TaskID: task}
		admission, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)
		require.NoError(t, err)
		conversationID = &admission.Chat.ConversationID
		return admission, cmd
	}
	answer := func(query string, parent *uuid.UUID, wantHistory []string, count int64) uuid.UUID {
		admission, _ := begin(query, parent, uuid.NewString())
		require.Equal(t, wantHistory, queriesOf(admission.Chat.History))
		require.Equal(t, count, admission.Chat.DialogueCount)
		require.NoError(t, usecase.CommitChatTurn(t.Context(), runnerScopeOf(fixture), biz.CommitChatTurnCmd{
			AssignedRevisionRef: biz.AssignedRevisionRef{DeploymentID: deployment.ID, RevisionID: revision.ID, AssignmentGeneration: deployment.Generation},
			MessageID:           admission.Chat.MessageID, Status: biz.ChatMessageStatusNormal, Answer: "answer " + query,
		}))
		return admission.Chat.MessageID
	}
	a := answer("a", nil, []string{}, 1)
	b := answer("b", &a, []string{"a"}, 2)
	answer("c", &b, []string{"a", "b"}, 3)
	c2 := answer("c2", &b, []string{"a", "b"}, 3)
	d, retry := begin("d", &c2, uuid.NewString())
	require.Equal(t, []string{"a", "b", "c2"}, queriesOf(d.Chat.History))
	require.EqualValues(t, 4, d.Chat.DialogueCount)
	// A newer root and another branch must not change the saved turn or its history.
	answer("new root", nil, []string{}, 1)
	answer("other branch", &a, []string{"a"}, 2)
	retried, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), retry)
	require.NoError(t, err)
	require.Equal(t, d.Chat, retried.Chat)
	row, err := fixture.messages.Get(t.Context(), biz.DeploymentRef{TenantID: deployment.TenantID, AppID: deployment.AppID, EnvironmentID: deployment.EnvironmentID}, d.Chat.MessageID)
	require.NoError(t, err)
	require.Equal(t, &c2, row.ParentMessageID)
	require.EqualValues(t, 4, row.DialogueCount)
}

func TestChatThreads_RejectParentsOutsideTheConversation(t *testing.T) {
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, &recordingFileGrantRepo{grant: mintedFileGrant()})
	first := answerTurn(t, usecase, fixture, deployment, revision, biz.BeginChatTurnCmd{Query: "first"}, "answer")
	second := answerTurn(t, usecase, fixture, deployment, revision, biz.BeginChatTurnCmd{Query: "second"}, "answer")
	for _, parent := range []uuid.UUID{second.MessageID, uuid.New()} {
		cmd := webAppBeginRun(deployment, revision)
		cmd.Chat = &biz.BeginChatTurnCmd{ConversationID: &first.ConversationID, ParentMessageID: &parent, Query: "continue", TaskID: uuid.NewString()}
		_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)
		require.ErrorIs(t, err, biz.ErrChatMessageNotFound)
	}
}

func TestChatThreads_WindowIsAppliedBeforeBranchSelection(t *testing.T) {
	limit := 3
	fixture, deployment, revision, usecase := chatflowRunAdmissionWithWindow(t, &recordingFileGrantRepo{grant: mintedFileGrant()}, &limit)
	first := answerTurn(t, usecase, fixture, deployment, revision, biz.BeginChatTurnCmd{Query: "first"}, "answer")
	for range 4 {
		answerTurn(t, usecase, fixture, deployment, revision, biz.BeginChatTurnCmd{ConversationID: &first.ConversationID, Query: "sibling"}, "answer")
	}
	cmd := webAppBeginRun(deployment, revision)
	cmd.Chat = &biz.BeginChatTurnCmd{ConversationID: &first.ConversationID, ParentMessageID: &first.MessageID, Query: "branch", TaskID: uuid.NewString()}
	admission, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)
	require.NoError(t, err)
	require.Empty(t, admission.Chat.History)
	require.EqualValues(t, 2, admission.Chat.DialogueCount)
}

func TestChatThreads_ServiceAPIKeepsSequentialHistory(t *testing.T) {
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, &recordingFileGrantRepo{grant: mintedFileGrant()})
	var conversation *uuid.UUID
	for i := range 3 {
		cmd := webAppBeginRun(deployment, revision)
		cmd.Principal = biz.RunPrincipal{Type: biz.RunPrincipalServiceAPIUser, ServiceAPIUser: "api-user"}
		arbitraryParent := uuid.New()
		cmd.Chat = &biz.BeginChatTurnCmd{ConversationID: conversation, ParentMessageID: &arbitraryParent, Query: "hello", TaskID: uuid.NewString()}
		admission, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)
		require.NoError(t, err)
		require.EqualValues(t, i+1, admission.Chat.DialogueCount)
		require.Len(t, admission.Chat.History, i)
		conversation = &admission.Chat.ConversationID
		require.NoError(t, usecase.CommitChatTurn(t.Context(), runnerScopeOf(fixture), biz.CommitChatTurnCmd{
			AssignedRevisionRef: biz.AssignedRevisionRef{DeploymentID: deployment.ID, RevisionID: revision.ID, AssignmentGeneration: deployment.Generation},
			MessageID:           admission.Chat.MessageID, Status: biz.ChatMessageStatusError,
		}))
		row, err := fixture.messages.Get(t.Context(), biz.DeploymentRef{TenantID: deployment.TenantID, AppID: deployment.AppID, EnvironmentID: deployment.EnvironmentID}, admission.Chat.MessageID)
		require.NoError(t, err)
		require.Equal(t, &uuid.Nil, row.ParentMessageID)
	}
}
