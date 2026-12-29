package biz_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/controltoken"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
)

type failingChatMessageRepo struct {
	biz.ChatMessageRepo
	createErr error
}

func (r *failingChatMessageRepo) AttachTx(
	tx basedata.Transaction,
) (basedata.AttachableTransactionalRepository[biz.ChatMessageTxRepo], error) {
	attached, err := r.ChatMessageRepo.AttachTx(tx)
	if err != nil {
		return nil, err
	}
	return &failingChatMessageTx{
		AttachableTransactionalRepository: attached,
		createErr:                         r.createErr,
	}, nil
}

type failingChatMessageTx struct {
	basedata.AttachableTransactionalRepository[biz.ChatMessageTxRepo]
	createErr error
}

func (r *failingChatMessageTx) Unwrap() biz.ChatMessageTxRepo {
	return failingChatMessageTxRepo{
		ChatMessageTxRepo: r.AttachableTransactionalRepository.Unwrap(),
		createErr:         r.createErr,
	}
}

type failingChatMessageTxRepo struct {
	biz.ChatMessageTxRepo
	createErr error
}

func (r failingChatMessageTxRepo) Create(context.Context, *biz.ChatMessage) error {
	return r.createErr
}

// recordingVariableRepo keeps the batch of the last Upsert on its way to the
// database, which is where a turn's duplicate updates are collapsed.
type recordingVariableRepo struct {
	biz.ConversationVariableRepo
	lastUpsert []*biz.ConversationVariable
}

func (r *recordingVariableRepo) AttachTx(
	tx basedata.Transaction,
) (basedata.AttachableTransactionalRepository[biz.ConversationVariableTxRepo], error) {
	attached, err := r.ConversationVariableRepo.AttachTx(tx)
	if err != nil {
		return nil, err
	}
	return &recordingVariableTx{AttachableTransactionalRepository: attached, recorder: r}, nil
}

type recordingVariableTx struct {
	basedata.AttachableTransactionalRepository[biz.ConversationVariableTxRepo]
	recorder *recordingVariableRepo
}

func (r *recordingVariableTx) Unwrap() biz.ConversationVariableTxRepo {
	return recordingVariableTxRepo{
		ConversationVariableTxRepo: r.AttachableTransactionalRepository.Unwrap(),
		recorder:                   r.recorder,
	}
}

type recordingVariableTxRepo struct {
	biz.ConversationVariableTxRepo
	recorder *recordingVariableRepo
}

func (r recordingVariableTxRepo) Upsert(ctx context.Context, variables []*biz.ConversationVariable) error {
	r.recorder.lastUpsert = variables
	return r.ConversationVariableTxRepo.Upsert(ctx, variables)
}

func chatflowRunAdmission(
	t *testing.T,
	minter biz.DifyFileGrantRepo,
) (*runnerFileFixture, *biz.Deployment, *biz.DeploymentRevision, *biz.RunUsecase) {
	t.Helper()
	return chatflowRunAdmissionWithWindow(t, minter, nil)
}

// chatflowRunAdmissionWithWindow serves a chatflow revision whose memory
// window is the one under test; a nil window is a revision deployed before
// the window was frozen.
func chatflowRunAdmissionWithWindow(
	t *testing.T,
	minter biz.DifyFileGrantRepo,
	memoryMessageLimit *int,
) (*runnerFileFixture, *biz.Deployment, *biz.DeploymentRevision, *biz.RunUsecase) {
	t.Helper()
	fixture := newRunnerFileFixture(t)
	revision := fixture.createRevision(t, &biz.DeploymentTarget{
		Kind:               appdeploy.KindChatflow,
		MemoryMessageLimit: memoryMessageLimit,
	})
	deployment := fixture.serve(t, revision)
	return fixture, deployment, revision, fixture.admission(
		minter,
		appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute},
	)
}

func legacyChatBeginRun(
	deployment *biz.Deployment,
	revision *biz.DeploymentRevision,
	chat *biz.BeginChatTurnCmd,
) biz.BeginRunCmd {
	cmd := webAppBeginRun(deployment, revision)
	if chat != nil && chat.TaskID == "" {
		// Every turn reaches BeginRun carrying the task id its gateway request
		// was issued, so a turn under test that names none is given one.
		chat.TaskID = uuid.NewString()
	}
	if chat != nil {
		parent := uuid.Nil
		chat.ParentMessageID = &parent
	}
	cmd.Chat = chat
	return cmd
}

// answerTurn plays a whole turn so the next one has something to replay.
func answerTurn(
	t *testing.T,
	usecase *biz.RunUsecase,
	fixture *runnerFileFixture,
	deployment *biz.Deployment,
	revision *biz.DeploymentRevision,
	chat biz.BeginChatTurnCmd,
	answer string,
	files ...biz.ChatMessageFile,
) *biz.ChatTurnContext {
	t.Helper()
	return endTurn(t, usecase, fixture, deployment, revision, chat,
		biz.ChatMessageStatusNormal, answer, files...)
}

func endTurn(
	t *testing.T,
	usecase *biz.RunUsecase,
	fixture *runnerFileFixture,
	deployment *biz.Deployment,
	revision *biz.DeploymentRevision,
	chat biz.BeginChatTurnCmd,
	status, answer string,
	files ...biz.ChatMessageFile,
) *biz.ChatTurnContext {
	t.Helper()
	admission, err := usecase.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		legacyChatBeginRun(deployment, revision, &chat),
	)
	require.NoError(t, err)
	require.NoError(t, usecase.CommitChatTurn(t.Context(), runnerScopeOf(fixture), biz.CommitChatTurnCmd{
		AssignedRevisionRef: biz.AssignedRevisionRef{
			DeploymentID:         deployment.ID,
			RevisionID:           revision.ID,
			AssignmentGeneration: deployment.Generation,
		},
		MessageID: admission.Chat.MessageID,
		Status:    status,
		Answer:    answer,
		Files:     files,
	}))
	return admission.Chat
}

func TestBeginRunOpensAConversationForTheFirstChatTurn(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
	cmd := webAppBeginRun(deployment, revision)
	cmd.Chat = &biz.BeginChatTurnCmd{
		Query:  "reset my password",
		Inputs: map[string]any{"locale": "en"},
		TaskID: "task-1",
	}

	admission, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)

	require.NoError(t, err)
	require.NotNil(t, admission.Chat)
	require.Equal(t, int64(1), admission.Chat.DialogueCount)
	require.Empty(t, admission.Chat.History)
	require.Empty(t, admission.Chat.Variables)

	ref := refOf(deployment)
	conversation, err := fixture.conversations.Get(t.Context(), ref, admission.Chat.ConversationID)
	require.NoError(t, err)
	require.Equal(t, deployment.ID, conversation.DeploymentID)
	require.Equal(t, "reset my password", conversation.Name)
	require.Empty(t, conversation.Introduction)
	require.Equal(t, map[string]any{"locale": "en"}, conversation.Inputs)
	require.Equal(t, cmd.Principal.EndUserID, conversation.FromEndUserID)
	require.Equal(t, string(biz.RunPrincipalWebAppEndUser), conversation.FromSubjectType)
	require.Equal(t, biz.ChatChannelWebApp, conversation.FromChannel)
	require.Equal(t, int64(1), conversation.DialogueCount)

	message, err := fixture.messages.Get(t.Context(), ref, admission.Chat.MessageID)
	require.NoError(t, err)
	require.Equal(t, admission.Chat.ConversationID, message.ConversationID)
	require.Equal(t, biz.ChatMessageStatusCreated, message.Status)
	require.Equal(t, "reset my password", message.Query)
	require.Equal(t, map[string]any{"locale": "en"}, message.Inputs)
	require.Equal(t, "task-1", message.TaskID)
}

func TestBeginRunNamesAConversationFromTheFirstTwentyRunes(t *testing.T) {
	tests := map[string]struct {
		query string
		want  string
	}{
		"twenty runes":     {query: strings.Repeat("好", 20), want: strings.Repeat("好", 20)},
		"twenty one runes": {query: strings.Repeat("好", 21), want: strings.Repeat("好", 20) + "…"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
			fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
			admission, err := usecase.BeginRun(
				t.Context(),
				runnerScopeOf(fixture),
				legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{Query: test.query}),
			)

			require.NoError(t, err)
			conversation, err := fixture.conversations.Get(t.Context(), refOf(deployment), admission.Chat.ConversationID)
			require.NoError(t, err)
			require.Equal(t, test.want, conversation.Name)
		})
	}
}

func TestBeginRunContinuesTheCallersOwnConversation(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
	first := answerTurn(t, usecase, fixture, deployment, revision,
		biz.BeginChatTurnCmd{Query: "who are you"}, "an assistant")

	admission, err := usecase.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{
			ConversationID: &first.ConversationID,
			Query:          "and what can you do",
		}),
	)

	require.NoError(t, err)
	require.Equal(t, first.ConversationID, admission.Chat.ConversationID)
	require.NotEqual(t, first.MessageID, admission.Chat.MessageID)
	require.Equal(t, int64(2), admission.Chat.DialogueCount)
	require.Equal(t, []biz.ChatHistoryTurn{{Query: "who are you", Answer: "an assistant"}}, admission.Chat.History)
}

func TestBeginRunHidesAConversationBelongingToAnotherSubject(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
	owned := answerTurn(t, usecase, fixture, deployment, revision,
		biz.BeginChatTurnCmd{Query: "mine"}, "yours")

	tests := map[string]func(*biz.BeginRunCmd){
		"another end user": func(cmd *biz.BeginRunCmd) { cmd.Principal.EndUserID = uuid.NewString() },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			cmd := legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{
				ConversationID: &owned.ConversationID,
				Query:          "let me in",
			})
			mutate(&cmd)

			_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)

			require.ErrorIs(t, err, biz.ErrConversationNotFound)
		})
	}
}

func TestBeginRunRequiresTheChatSegmentAndTheRevisionKindToAgree(t *testing.T) {
	tests := map[string]struct {
		kind appdeploy.Kind
		chat *biz.BeginChatTurnCmd
	}{
		"chat segment on a workflow revision": {
			kind: appdeploy.KindWorkflow,
			chat: &biz.BeginChatTurnCmd{Query: "hello"},
		},
		"no chat segment on a chatflow revision": {
			kind: appdeploy.KindChatflow,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
			fixture, deployment, revision, usecase := servedRunAdmissionOfKind(
				t, minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute}, test.kind,
			)

			_, err := usecase.BeginRun(
				t.Context(),
				runnerScopeOf(fixture),
				legacyChatBeginRun(deployment, revision, test.chat),
			)

			require.ErrorIs(t, err, biz.ErrInvalidArgument)
			require.Empty(t, minter.requests)
		})
	}
}

func TestBeginRunRejectsAChatTurnWithoutAQuery(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)

	_, err := usecase.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{}),
	)

	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

func TestBeginRunReplaysHistoryToTheRevisionsMemoryWindow(t *testing.T) {
	tests := map[string]struct {
		window *int
		seeded int
		want   []string
	}{
		"a revision deployed before the window was frozen falls back to dify's ceiling": {
			window: nil,
			seeded: 22,
			want:   []string{"q1", "q22"},
		},
		"a graph with no memory node replays nothing": {
			window: new(0),
			seeded: 3,
			want:   nil,
		},
		"a window of one leaves room only for the turn in flight": {
			window: new(1),
			seeded: 3,
			want:   nil,
		},
		"a window of fifty replays forty-nine turns": {
			window: new(50),
			seeded: 60,
			want:   []string{"q12", "q60"},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
			fixture, deployment, revision, usecase := chatflowRunAdmissionWithWindow(t, minter, test.window)
			conversationID := seedAnsweredTurns(t, usecase, fixture, deployment, revision, test.seeded, "ok")

			admission, err := usecase.BeginRun(
				t.Context(),
				runnerScopeOf(fixture),
				legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{
					ConversationID: &conversationID,
					Query:          "next",
				}),
			)

			require.NoError(t, err)
			if test.want == nil {
				require.Empty(t, admission.Chat.History)
				return
			}
			oldest, newest := test.want[0], test.want[1]
			require.Equal(t, oldest, admission.Chat.History[0].Query)
			require.Equal(t, newest, admission.Chat.History[len(admission.Chat.History)-1].Query)
			require.NotContains(t, queriesOf(admission.Chat.History), "next",
				"the turn in flight is never part of its own history")
		})
	}
}

func TestBeginRunReplaysUnansweredAndFailedTurnsTheWayDifyDoes(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
	first := endTurn(t, usecase, fixture, deployment, revision,
		biz.BeginChatTurnCmd{Query: "q1"}, biz.ChatMessageStatusStopped, "half an ")
	endTurn(t, usecase, fixture, deployment, revision,
		biz.BeginChatTurnCmd{ConversationID: &first.ConversationID, Query: "q2"},
		biz.ChatMessageStatusError, "")
	// A turn another run left open: dify replays it as a question nobody
	// answered, and so do we.
	_, err := usecase.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{
			ConversationID: &first.ConversationID,
			Query:          "q3",
		}),
	)
	require.NoError(t, err)

	admission, err := usecase.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{
			ConversationID: &first.ConversationID,
			Query:          "q4",
		}),
	)

	require.NoError(t, err)
	require.Equal(t, []biz.ChatHistoryTurn{
		{Query: "q1", Answer: "half an "},
		{Query: "q2"},
		{Query: "q3"},
	}, admission.Chat.History)
}

func queriesOf(history []biz.ChatHistoryTurn) []string {
	queries := make([]string, len(history))
	for i, turn := range history {
		queries[i] = turn.Query
	}
	return queries
}

func seedAnsweredTurns(
	t *testing.T,
	usecase *biz.RunUsecase,
	fixture *runnerFileFixture,
	deployment *biz.Deployment,
	revision *biz.DeploymentRevision,
	turns int,
	answer string,
) uuid.UUID {
	t.Helper()
	var conversationID uuid.UUID
	for turn := 1; turn <= turns; turn++ {
		chat := biz.BeginChatTurnCmd{Query: "q" + strconv.Itoa(turn)}
		if conversationID != uuid.Nil {
			chat.ConversationID = &conversationID
		}
		conversationID = answerTurn(t, usecase, fixture, deployment, revision, chat, answer).ConversationID
	}
	return conversationID
}

func TestBeginRunCarriesHistoryFilesThroughTheLenientBatch(t *testing.T) {
	keptID, goneID := uuid.New(), uuid.New()
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
	first := answerTurn(t, usecase, fixture, deployment, revision,
		biz.BeginChatTurnCmd{Query: "look at these"}, "sure",
		biz.ChatMessageFile{
			FileID: keptID, Kind: "upload", Name: "kept.pdf", BelongsTo: biz.ChatMessageFileBelongsToUser,
		},
		biz.ChatMessageFile{
			FileID: goneID, Kind: "upload", Name: "gone.pdf", BelongsTo: biz.ChatMessageFileBelongsToUser,
		},
	)
	minter.grant = &biz.FileGrant{
		Grant:     "grant-token",
		ExpiresAt: time.Now().UTC().Add(time.Hour),
		OptionalFiles: []biz.RunFile{
			{ID: keptID, Kind: biz.RunFileKindUpload, Name: "kept.pdf"},
		},
	}

	admission, err := usecase.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{
			ConversationID: &first.ConversationID,
			Query:          "and again",
		}),
	)

	require.NoError(t, err)
	require.Len(t, minter.requests, 2)
	require.ElementsMatch(t, []biz.RunFileRef{
		{ID: keptID, Kind: biz.RunFileKindUpload},
		{ID: goneID, Kind: biz.RunFileKindUpload},
	}, minter.requests[1].OptionalFiles)
	require.Empty(t, minter.requests[1].Files)
	require.Len(t, admission.Chat.History, 1)
	require.Len(t, admission.Chat.History[0].Files, 1)
	require.Equal(t, keptID, admission.Chat.History[0].Files[0].FileID)
	require.Equal(t, "kept.pdf", admission.Chat.History[0].Files[0].Name)
}

func TestBeginRunRejectsAPlainTextTurnWhileTheFileServiceIsDown(t *testing.T) {
	minter := &recordingFileGrantRepo{err: biz.ErrFileGrantUnavailable}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)

	_, err := usecase.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{Query: "still here?"}),
	)

	require.ErrorIs(t, err, biz.ErrFileGrantUnavailable)
}

func TestBeginRunLeavesTheTurnUncountedWhenTheMessageRowFails(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
	first := answerTurn(t, usecase, fixture, deployment, revision,
		biz.BeginChatTurnCmd{Query: "one"}, "two")
	writeErr := errors.New("insert chat message: disk full")
	fixture.messages = &failingChatMessageRepo{ChatMessageRepo: fixture.messages, createErr: writeErr}
	broken := fixture.admission(minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute})

	_, err := broken.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{
			ConversationID: &first.ConversationID,
			Query:          "three",
		}),
	)

	require.ErrorIs(t, err, writeErr)
	conversation, err := fixture.conversations.Get(t.Context(), refOf(deployment), first.ConversationID)
	require.NoError(t, err)
	require.Equal(t, int64(1), conversation.DialogueCount)
}

// racingConversationRepo runs a competing turn the first time one reads its
// conversation, which lands the other turn's row between this one's prepare
// and its open.
type racingConversationRepo struct {
	biz.ConversationRepo
	afterGet func()
}

func (r *racingConversationRepo) Get(
	ctx context.Context,
	ref biz.DeploymentRef,
	id uuid.UUID,
) (*biz.Conversation, error) {
	conversation, err := r.ConversationRepo.Get(ctx, ref, id)
	if err != nil {
		return nil, err
	}
	if r.afterGet != nil {
		afterGet := r.afterGet
		r.afterGet = nil
		afterGet()
	}
	return conversation, nil
}

func TestBeginRunRejectsAChatTurnWithoutAUsableTaskID(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)

	for name, taskID := range map[string]string{
		"none":     "",
		"too long": strings.Repeat("t", 256),
	} {
		t.Run(name, func(t *testing.T) {
			cmd := webAppBeginRun(deployment, revision)
			cmd.Chat = &biz.BeginChatTurnCmd{Query: "hello", TaskID: taskID}

			_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)

			require.ErrorIs(t, err, biz.ErrInvalidArgument)
		})
	}
	require.Empty(t, minter.requests)
}

// A run refused after its turn was planned must leave the ledger as it found
// it. Dify replays a turn with an empty answer as a question nobody answered,
// so a row no run ever used would become the next turn's memory.
func TestBeginRunRecordsNoTurnWhenAdmissionRefusesTheRun(t *testing.T) {
	tests := map[string]struct {
		minter *recordingFileGrantRepo
		refuse func(*testing.T, *runnerFileFixture, *biz.Deployment) *biz.Deployment
		files  bool
		want   error
	}{
		"the files it named cannot be vouched for": {
			minter: &recordingFileGrantRepo{err: biz.ErrRunFileNotFound},
			files:  true,
			want:   biz.ErrRunFileNotFound,
		},
		"the revision was undeployed while minting": {
			minter: &recordingFileGrantRepo{grant: mintedFileGrant()},
			refuse: func(t *testing.T, fixture *runnerFileFixture, deployment *biz.Deployment) *biz.Deployment {
				return fixture.undeployBetweenAdmissionReads(t, deployment)
			},
			want: biz.ErrRevisionNotFound,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			fixture := newRunnerFileFixture(t)
			revision := fixture.createRevision(t, &biz.DeploymentTarget{Kind: appdeploy.KindChatflow})
			deployment := fixture.serve(t, revision)
			if test.refuse != nil {
				deployment = test.refuse(t, fixture, deployment)
			}
			usecase := fixture.admission(test.minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute})
			cmd := legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{Query: "answer me"})
			if test.files {
				cmd.Files = []biz.RunFileRef{{ID: uuid.New(), Kind: biz.RunFileKindUpload}}
			}

			_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)

			require.ErrorIs(t, err, test.want)
			conversations, listErr := fixture.conversations.List(t.Context(), biz.ConversationListQuery{
				Ref:             refOf(deployment),
				FromEndUserID:   cmd.Principal.EndUserID,
				FromSubjectType: string(cmd.Principal.Type),
				Limit:           10,
			})
			require.NoError(t, listErr)
			require.Empty(t, conversations)
		})
	}
}

// The runner retries a BeginRun whose response it lost. The turn its task id
// already opened is the turn it gets back, counted once.
func TestBeginRunRejoinsTheTurnItsTaskIDAlreadyOpened(t *testing.T) {
	tests := map[string]bool{
		"opening a conversation":    false,
		"continuing a conversation": true,
	}
	for name, continuing := range tests {
		t.Run(name, func(t *testing.T) {
			minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
			fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
			chat := biz.BeginChatTurnCmd{Query: "answer me", TaskID: uuid.NewString()}
			wantDialogue := int64(1)
			if continuing {
				first := answerTurn(t, usecase, fixture, deployment, revision,
					biz.BeginChatTurnCmd{Query: "one"}, "two")
				chat.ConversationID = &first.ConversationID
				wantDialogue = 2
			}
			opened, err := usecase.BeginRun(
				t.Context(), runnerScopeOf(fixture), legacyChatBeginRun(deployment, revision, &chat))
			require.NoError(t, err)

			retried, err := usecase.BeginRun(
				t.Context(), runnerScopeOf(fixture), legacyChatBeginRun(deployment, revision, &chat))

			require.NoError(t, err)
			require.Equal(t, opened.Chat, retried.Chat)
			require.Equal(t, wantDialogue, retried.Chat.DialogueCount)
			requireTurnsRecorded(t, fixture, deployment, retried.Chat.ConversationID, int(wantDialogue))
		})
	}
}

// Two requests carrying one task id reach open together: the unique pair lets
// one through and hands the other the turn it opened.
func TestBeginRunSettlesTwoTurnsRacingOnOneTaskID(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
	first := answerTurn(t, usecase, fixture, deployment, revision,
		biz.BeginChatTurnCmd{Query: "one"}, "two")
	racing := biz.BeginChatTurnCmd{
		ConversationID: &first.ConversationID,
		Query:          "three",
		TaskID:         uuid.NewString(),
	}
	var winner *biz.ChatTurnContext
	fixture.conversations = &racingConversationRepo{
		ConversationRepo: fixture.conversations,
		afterGet: func() {
			admission, err := usecase.BeginRun(
				t.Context(), runnerScopeOf(fixture), legacyChatBeginRun(deployment, revision, &racing))
			require.NoError(t, err)
			winner = admission.Chat
		},
	}
	loser := fixture.admission(minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute})

	admission, err := loser.BeginRun(
		t.Context(), runnerScopeOf(fixture), legacyChatBeginRun(deployment, revision, &racing))

	require.NoError(t, err)
	require.Equal(t, winner.MessageID, admission.Chat.MessageID)
	require.Equal(t, int64(2), admission.Chat.DialogueCount)
	require.Equal(t, []string{"one"}, queriesOf(admission.Chat.History))
	requireTurnsRecorded(t, fixture, deployment, first.ConversationID, 2)
}

// requireTurnsRecorded asserts a conversation holds exactly the turns it
// counts, which is what a turn opened twice would break.
func requireTurnsRecorded(
	t *testing.T,
	fixture *runnerFileFixture,
	deployment *biz.Deployment,
	conversationID uuid.UUID,
	turns int,
) {
	t.Helper()
	conversation, err := fixture.conversations.Get(t.Context(), refOf(deployment), conversationID)
	require.NoError(t, err)
	require.Equal(t, int64(turns), conversation.DialogueCount)
	messages, err := fixture.messages.ListByConversation(t.Context(), conversationID, nil, nil, turns+1)
	require.NoError(t, err)
	require.Len(t, messages, turns)
}

func TestCommitChatTurnRecordsEveryTerminalStatus(t *testing.T) {
	for _, status := range []string{
		biz.ChatMessageStatusNormal,
		biz.ChatMessageStatusStopped,
		biz.ChatMessageStatusError,
	} {
		t.Run(status, func(t *testing.T) {
			minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
			fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
			admission, err := usecase.BeginRun(
				t.Context(),
				runnerScopeOf(fixture),
				legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{Query: "hello"}),
			)
			require.NoError(t, err)
			failure := "model refused"
			fileID := uuid.New()

			require.NoError(t, usecase.CommitChatTurn(t.Context(), runnerScopeOf(fixture), biz.CommitChatTurnCmd{
				AssignedRevisionRef: assignedRevisionOf(deployment, revision),
				MessageID:           admission.Chat.MessageID,
				Status:              status,
				Answer:              "partial",
				Error:               &failure,
				TotalTokens:         42,
				Usage:               map[string]any{"prompt_tokens": float64(12)},
				Files: []biz.ChatMessageFile{{
					FileID: fileID, Kind: "tool", Name: "chart.png", BelongsTo: biz.ChatMessageFileBelongsToAssistant,
				}},
			}))

			message, err := fixture.messages.Get(t.Context(), refOf(deployment), admission.Chat.MessageID)
			require.NoError(t, err)
			require.Equal(t, status, message.Status)
			require.Equal(t, "partial", message.Answer)
			require.Equal(t, &failure, message.Error)
			require.Equal(t, int64(42), message.TotalTokens)
			require.Equal(t, map[string]any{"prompt_tokens": float64(12)}, message.Usage)
			require.Len(t, message.Files, 1)
			require.Equal(t, fileID, message.Files[0].FileID)
			require.Equal(t, "tool", message.Files[0].Kind)
			require.Equal(t, "chart.png", message.Files[0].Name)
			require.Equal(t, biz.ChatMessageFileBelongsToAssistant, message.Files[0].BelongsTo)
		})
	}
}

func TestCommitChatTurnAcceptsARetryOfATurnItAlreadyClosed(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
	admission, err := usecase.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{Query: "hello"}),
	)
	require.NoError(t, err)
	commit := biz.CommitChatTurnCmd{
		AssignedRevisionRef: assignedRevisionOf(deployment, revision),
		MessageID:           admission.Chat.MessageID,
		Status:              biz.ChatMessageStatusNormal,
		Answer:              "first answer",
	}
	require.NoError(t, usecase.CommitChatTurn(t.Context(), runnerScopeOf(fixture), commit))

	commit.Answer = "second answer"
	require.NoError(t, usecase.CommitChatTurn(t.Context(), runnerScopeOf(fixture), commit))

	message, err := fixture.messages.Get(t.Context(), refOf(deployment), admission.Chat.MessageID)
	require.NoError(t, err)
	require.Equal(t, "first answer", message.Answer)
}

func TestCommitChatTurnInstallsAndReplacesConversationVariables(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
	first := answerTurnWithVariables(t, usecase, fixture, deployment, revision,
		biz.BeginChatTurnCmd{Query: "remember one"},
		[]biz.ConversationVariable{{Name: "topic", ValueType: "string", Data: `"billing"`}},
	)
	answerTurnWithVariables(t, usecase, fixture, deployment, revision,
		biz.BeginChatTurnCmd{ConversationID: &first, Query: "remember two"},
		[]biz.ConversationVariable{
			{Name: "topic", ValueType: "string", Data: `"refunds"`},
			{Name: "step", ValueType: "number", Data: "2"},
		},
	)

	admission, err := usecase.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{
			ConversationID: &first,
			Query:          "what do you remember",
		}),
	)

	require.NoError(t, err)
	require.Len(t, admission.Chat.Variables, 2)
	require.Equal(t, "step", admission.Chat.Variables[0].Name)
	require.Equal(t, "2", admission.Chat.Variables[0].Data)
	require.Equal(t, "topic", admission.Chat.Variables[1].Name)
	require.Equal(t, `"refunds"`, admission.Chat.Variables[1].Data)
	require.Equal(t, deployment.TenantID, admission.Chat.Variables[1].TenantID)
}

func TestCommitChatTurnKeepsOnlyTheLastUpdateOfARepeatedVariable(t *testing.T) {
	fixture := newRunnerFileFixture(t)
	revision := fixture.createRevision(t, &biz.DeploymentTarget{Kind: appdeploy.KindChatflow})
	deployment := fixture.serve(t, revision)
	recorder := &recordingVariableRepo{ConversationVariableRepo: fixture.variables}
	fixture.variables = recorder
	usecase := fixture.admission(
		&recordingFileGrantRepo{grant: mintedFileGrant()},
		appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute},
	)

	conversationID := answerTurnWithVariables(t, usecase, fixture, deployment, revision,
		biz.BeginChatTurnCmd{Query: "remember"},
		[]biz.ConversationVariable{
			{Name: "topic", ValueType: "string", Data: `"billing"`},
			{Name: "step", ValueType: "number", Data: "1"},
			{Name: "topic", ValueType: "string", Data: `"refunds"`},
		},
	)

	require.Len(t, recorder.lastUpsert, 2)
	require.Equal(t, "topic", recorder.lastUpsert[0].Name)
	require.Equal(t, `"refunds"`, recorder.lastUpsert[0].Data)
	require.Equal(t, "step", recorder.lastUpsert[1].Name)
	stored, err := fixture.variables.ListByConversation(t.Context(), refOf(deployment), conversationID)
	require.NoError(t, err)
	require.Len(t, stored, 2)
	require.Equal(t, "topic", stored[1].Name)
	require.Equal(t, `"refunds"`, stored[1].Data)
}

func answerTurnWithVariables(
	t *testing.T,
	usecase *biz.RunUsecase,
	fixture *runnerFileFixture,
	deployment *biz.Deployment,
	revision *biz.DeploymentRevision,
	chat biz.BeginChatTurnCmd,
	updates []biz.ConversationVariable,
) uuid.UUID {
	t.Helper()
	admission, err := usecase.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		legacyChatBeginRun(deployment, revision, &chat),
	)
	require.NoError(t, err)
	require.NoError(t, usecase.CommitChatTurn(t.Context(), runnerScopeOf(fixture), biz.CommitChatTurnCmd{
		AssignedRevisionRef: assignedRevisionOf(deployment, revision),
		MessageID:           admission.Chat.MessageID,
		Status:              biz.ChatMessageStatusNormal,
		Answer:              "noted",
		VariableUpdates:     updates,
	}))
	return admission.Chat.ConversationID
}

func TestCommitChatTurnRejectsAnUnfencedRunner(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
	admission, err := usecase.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{Query: "hello"}),
	)
	require.NoError(t, err)

	ref := assignedRevisionOf(deployment, revision)
	ref.RevisionID = uuid.New()
	err = usecase.CommitChatTurn(t.Context(), runnerScopeOf(fixture), biz.CommitChatTurnCmd{
		AssignedRevisionRef: ref,
		MessageID:           admission.Chat.MessageID,
		Status:              biz.ChatMessageStatusNormal,
	})

	require.ErrorIs(t, err, biz.ErrRevisionNotFound)
}

func TestCommitChatTurnRejectsAMessageFromAnotherDeployment(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)

	err := usecase.CommitChatTurn(t.Context(), runnerScopeOf(fixture), biz.CommitChatTurnCmd{
		AssignedRevisionRef: assignedRevisionOf(deployment, revision),
		MessageID:           uuid.New(),
		Status:              biz.ChatMessageStatusNormal,
	})

	require.ErrorIs(t, err, biz.ErrChatMessageNotFound)
}

func TestCommitChatTurnRejectsAStatusThatIsNotTerminal(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)

	for _, status := range []string{"", biz.ChatMessageStatusCreated, "done"} {
		err := usecase.CommitChatTurn(t.Context(), runnerScopeOf(fixture), biz.CommitChatTurnCmd{
			AssignedRevisionRef: assignedRevisionOf(deployment, revision),
			MessageID:           uuid.New(),
			Status:              status,
		})

		require.ErrorIs(t, err, biz.ErrInvalidArgument)
	}
}

func TestCommitChatTurnClosesATurnAfterItsRevisionRetires(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
	begin := legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{Query: "hello"})
	admission, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), begin)
	require.NoError(t, err)
	ref := assignedRevisionOf(deployment, revision)
	retireRevision(t, fixture, ref)

	require.NoError(t, usecase.CommitChatTurn(t.Context(), runnerScopeOf(fixture), biz.CommitChatTurnCmd{
		AssignedRevisionRef: ref,
		MessageID:           admission.Chat.MessageID,
		Status:              biz.ChatMessageStatusStopped,
		Answer:              "stopped halfway",
	}))

	message, err := fixture.messages.Get(t.Context(), refOf(deployment), admission.Chat.MessageID)
	require.NoError(t, err)
	require.Equal(t, biz.ChatMessageStatusStopped, message.Status)
	require.Equal(t, "stopped halfway", message.Answer)

	begin.Chat = &biz.BeginChatTurnCmd{Query: "hello again", TaskID: uuid.NewString()}
	_, err = usecase.BeginRun(t.Context(), runnerScopeOf(fixture), begin)
	require.ErrorIs(t, err, biz.ErrRevisionRetired)
}

func TestCommitChatTurnClosesATurnWhileTheEnvironmentIsDeleting(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
	begin := legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{Query: "hello"})
	admission, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), begin)
	require.NoError(t, err)
	require.NoError(t, fixture.environments.CASStatus(
		t.Context(),
		fixture.environment.ID,
		fixture.environment.Version,
		appdeploy.EnvironmentStatusDeleting,
		"",
		nil,
	))

	require.NoError(t, usecase.CommitChatTurn(t.Context(), runnerScopeOf(fixture), biz.CommitChatTurnCmd{
		AssignedRevisionRef: assignedRevisionOf(deployment, revision),
		MessageID:           admission.Chat.MessageID,
		Status:              biz.ChatMessageStatusNormal,
		Answer:              "answered anyway",
	}))

	message, err := fixture.messages.Get(t.Context(), refOf(deployment), admission.Chat.MessageID)
	require.NoError(t, err)
	require.Equal(t, biz.ChatMessageStatusNormal, message.Status)
	require.Equal(t, "answered anyway", message.Answer)

	begin.Chat = &biz.BeginChatTurnCmd{Query: "hello again", TaskID: uuid.NewString()}
	_, err = usecase.BeginRun(t.Context(), runnerScopeOf(fixture), begin)
	require.ErrorIs(t, err, biz.ErrEnvironmentNotReady)
}

func TestCommitChatTurnRejectsAGenerationNobodyWasAssigned(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
	admission, err := usecase.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{Query: "hello"}),
	)
	require.NoError(t, err)
	ref := assignedRevisionOf(deployment, revision)
	ref.AssignmentGeneration = deployment.Generation + 7

	err = usecase.CommitChatTurn(t.Context(), runnerScopeOf(fixture), biz.CommitChatTurnCmd{
		AssignedRevisionRef: ref,
		MessageID:           admission.Chat.MessageID,
		Status:              biz.ChatMessageStatusNormal,
	})

	require.ErrorIs(t, err, biz.ErrRevisionNotFound)
}

func TestCommitChatTurnRejectsAScopeThatOwnsAnotherTenant(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
	admission, err := usecase.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{Query: "hello"}),
	)
	require.NoError(t, err)
	scope := runnerScopeOf(fixture)
	scope.TenantID = uuid.New()
	scope.DeploymentID = deployment.ID

	err = usecase.CommitChatTurn(t.Context(), scope, biz.CommitChatTurnCmd{
		AssignedRevisionRef: assignedRevisionOf(deployment, revision),
		MessageID:           admission.Chat.MessageID,
		Status:              biz.ChatMessageStatusNormal,
	})

	require.ErrorIs(t, err, controltoken.ErrInvalidControlTokenScope)
}

func TestBeginRunRefusesToRejoinATurnItAlreadyAnswered(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := chatflowRunAdmission(t, minter)
	chat := biz.BeginChatTurnCmd{Query: "hello", TaskID: uuid.NewString()}
	admission, err := usecase.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		legacyChatBeginRun(deployment, revision, &chat),
	)
	require.NoError(t, err)
	require.NoError(t, usecase.CommitChatTurn(t.Context(), runnerScopeOf(fixture), biz.CommitChatTurnCmd{
		AssignedRevisionRef: assignedRevisionOf(deployment, revision),
		MessageID:           admission.Chat.MessageID,
		Status:              biz.ChatMessageStatusNormal,
		Answer:              "the answer",
	}))

	_, err = usecase.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		legacyChatBeginRun(deployment, revision, &chat),
	)

	require.ErrorIs(t, err, biz.ErrChatMessageAlreadyCommitted)
	message, err := fixture.messages.Get(t.Context(), refOf(deployment), admission.Chat.MessageID)
	require.NoError(t, err)
	require.Equal(t, biz.ChatMessageStatusNormal, message.Status)
	require.Equal(t, "the answer", message.Answer)
}

func retireRevision(t *testing.T, fixture *runnerFileFixture, ref biz.AssignedRevisionRef) {
	t.Helper()
	fixture.serve(t, fixture.createRevision(t, &biz.DeploymentTarget{Kind: appdeploy.KindChatflow}))
	now := time.Now().UTC()
	createRevisionRetirementInTx(t, fixture.retirements, &biz.RevisionRetirement{
		ID:                   uuid.New(),
		DeploymentID:         ref.DeploymentID,
		RevisionID:           ref.RevisionID,
		AssignmentGeneration: ref.AssignmentGeneration,
		State:                appdeploy.RevisionRetirementStatePending,
		ForcePruneAt:         now.Add(time.Minute),
		CreatedAt:            now,
		UpdatedAt:            now,
	})
}

func assignedRevisionOf(deployment *biz.Deployment, revision *biz.DeploymentRevision) biz.AssignedRevisionRef {
	return biz.AssignedRevisionRef{
		DeploymentID:         deployment.ID,
		RevisionID:           revision.ID,
		AssignmentGeneration: deployment.Generation,
	}
}

func TestBeginRunReplaysHistoryFilesOnlyWhileUploadsAreOn(t *testing.T) {
	tests := map[string]struct {
		policy    *appdeploy.FilePolicy
		wantFiles bool
	}{
		"a revision deployed before the policy replays its files": {
			wantFiles: true,
		},
		"an app that still accepts files replays them": {
			policy:    &appdeploy.FilePolicy{Enabled: true},
			wantFiles: true,
		},
		"an app whose owner turned uploads off replays none": {
			policy: &appdeploy.FilePolicy{},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			fileID := uuid.New()
			minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
			fixture := newRunnerFileFixture(t)
			revision := fixture.createRevision(t, &biz.DeploymentTarget{
				Kind:       appdeploy.KindChatflow,
				FilePolicy: test.policy,
			})
			deployment := fixture.serve(t, revision)
			usecase := fixture.admission(minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute})
			first := answerTurn(t, usecase, fixture, deployment, revision,
				biz.BeginChatTurnCmd{Query: "look at this"}, "sure",
				biz.ChatMessageFile{
					FileID: fileID, Kind: "upload", Name: "kept.pdf", BelongsTo: biz.ChatMessageFileBelongsToUser,
				},
			)
			minter.grant = &biz.FileGrant{
				Grant:         "grant-token",
				ExpiresAt:     time.Now().UTC().Add(time.Hour),
				OptionalFiles: []biz.RunFile{{ID: fileID, Kind: biz.RunFileKindUpload, Name: "kept.pdf"}},
			}

			admission, err := usecase.BeginRun(
				t.Context(),
				runnerScopeOf(fixture),
				legacyChatBeginRun(deployment, revision, &biz.BeginChatTurnCmd{
					ConversationID: &first.ConversationID,
					Query:          "and again",
				}),
			)

			require.NoError(t, err)
			require.Len(t, admission.Chat.History, 1)
			if !test.wantFiles {
				require.Empty(t, admission.Chat.History[0].Files)
				require.Empty(t, minter.requests[1].OptionalFiles,
					"a turn that replays no attachment asks Dify for none")
				return
			}
			require.Len(t, admission.Chat.History[0].Files, 1)
			require.Len(t, minter.requests, 2)
			require.Equal(t, []biz.RunFileRef{{ID: fileID, Kind: biz.RunFileKindUpload}}, minter.requests[1].OptionalFiles)
		})
	}
}
