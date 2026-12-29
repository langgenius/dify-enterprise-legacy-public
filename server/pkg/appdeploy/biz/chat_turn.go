package biz

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data"
)

var (
	ErrConversationNotFound        = errors.New("conversation not found")
	ErrConversationCursorNotFound  = errors.New("conversation cursor not found")
	ErrChatMessageNotFound         = errors.New("chat message not found")
	ErrChatMessageFileNotFound     = errors.New("chat message file not found")
	ErrChatMessageAlreadyCommitted = errors.New("chat message is already committed")
	ErrChatTurnAlreadyOpen         = errors.New("a chat turn is already open for this task")
)

const (
	ChatMessageStatusCreated = "created"
	ChatMessageStatusNormal  = "normal"
	ChatMessageStatusStopped = "stopped"
	ChatMessageStatusError   = "error"
)

const (
	ChatMessageFileBelongsToUser      = "user"
	ChatMessageFileBelongsToAssistant = "assistant"
)

const (
	// maxConversationNameBytes, maxConversationSubjectBytes and
	// maxChatTaskIDBytes are the widths ent validates the columns they feed
	// against, which it counts in bytes.
	maxConversationNameBytes    = 255
	maxConversationSubjectBytes = 255
	maxChatTaskIDBytes          = 255

	maxChatVariableUpdates = 100
)

type Conversation struct {
	ID              uuid.UUID
	TenantID        uuid.UUID
	AppID           uuid.UUID
	EnvironmentID   uuid.UUID
	DeploymentID    uuid.UUID
	Name            string
	Introduction    string
	Inputs          map[string]any
	FromEndUserID   string
	FromSubjectType string
	FromChannel     string
	DialogueCount   int64
	IsDeleted       bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// ownedBy is the one ownership rule a conversation has, shared by the turn
// path and the query path so neither can drift into showing a conversation to
// somebody else.
func (c *Conversation) ownedBy(subject runSubject) bool {
	return !c.IsDeleted &&
		c.FromEndUserID == subject.id &&
		c.FromSubjectType == string(subject.principalType)
}

type ConversationSortBy string

const (
	ConversationSortCreatedAtAsc  ConversationSortBy = "created_at"
	ConversationSortCreatedAtDesc ConversationSortBy = "-created_at"
	ConversationSortUpdatedAtAsc  ConversationSortBy = "updated_at"
	ConversationSortUpdatedAtDesc ConversationSortBy = "-updated_at"
)

func (s ConversationSortBy) Valid() bool {
	switch s {
	case ConversationSortCreatedAtAsc,
		ConversationSortCreatedAtDesc,
		ConversationSortUpdatedAtAsc,
		ConversationSortUpdatedAtDesc:
		return true
	default:
		return false
	}
}

// ConversationListQuery selects one end user's conversations in one
// app+environment.
type ConversationListQuery struct {
	Ref             DeploymentRef
	FromEndUserID   string
	FromSubjectType string
	ExcludePinned   bool
	Before          *uuid.UUID
	SortBy          ConversationSortBy
	Limit           int
}

type ConversationPin struct {
	ID              uuid.UUID
	TenantID        uuid.UUID
	AppID           uuid.UUID
	EnvironmentID   uuid.UUID
	ConversationID  uuid.UUID
	FromEndUserID   string
	FromSubjectType string
	CreatedAt       time.Time
}

type ConversationPinListQuery struct {
	Ref             DeploymentRef
	FromEndUserID   string
	FromSubjectType string
	Before          *uuid.UUID
	Limit           int
}

type ChatMessageFile struct {
	FileID    uuid.UUID
	Kind      string
	Name      string
	Size      int64
	MIMEType  string
	Extension string
	BelongsTo string
}

func (f ChatMessageFile) RelationID(messageID uuid.UUID, index int) uuid.UUID {
	return uuid.NewSHA1(messageID, []byte(strconv.Itoa(index)+":"+f.FileID.String()))
}

type ChatMessage struct {
	ID              uuid.UUID
	ConversationID  uuid.UUID
	ParentMessageID *uuid.UUID
	DialogueCount   int64
	TenantID        uuid.UUID
	AppID           uuid.UUID
	EnvironmentID   uuid.UUID
	Query           string
	Inputs          map[string]any
	Answer          string
	Status          string
	Error           *string
	TotalTokens     int64
	Usage           map[string]any
	MessageMetadata map[string]any
	Files           []ChatMessageFile
	TaskID          string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// ChatMessageCommitCmd backfills the terminal fields of a message row that
// was pre-created in the created status when its turn began. It never
// touches query/inputs/task_id: those are set once at Create and are the
// caller's record of what was asked, not what Commit answers.
type ChatMessageCommitCmd struct {
	ID              uuid.UUID
	Status          string
	Answer          string
	Error           *string
	TotalTokens     int64
	Usage           map[string]any
	MessageMetadata map[string]any
	Files           []ChatMessageFile
	UpdatedAt       time.Time
}

type ConversationRepo interface {
	data.AttachableTransactionalRepository[ConversationTxRepo]
	Get(ctx context.Context, ref DeploymentRef, id uuid.UUID) (*Conversation, error)
	List(ctx context.Context, query ConversationListQuery) ([]*Conversation, error)
	Rename(ctx context.Context, ref DeploymentRef, id uuid.UUID, name string, updatedAt time.Time) error
	SoftDelete(ctx context.Context, ref DeploymentRef, id uuid.UUID, updatedAt time.Time) error
}

// ConversationTxRepo is available only inside a ConversationRepo transaction.
type ConversationTxRepo interface {
	Create(ctx context.Context, conversation *Conversation) error
	SoftDelete(ctx context.Context, ref DeploymentRef, id uuid.UUID, updatedAt time.Time) error
	TouchDialogue(ctx context.Context, id uuid.UUID, updatedAt time.Time) error
	Touch(ctx context.Context, id uuid.UUID, updatedAt time.Time) error
}

type ConversationPinRepo interface {
	data.AttachableTransactionalRepository[ConversationPinTxRepo]
	Pin(ctx context.Context, pin *ConversationPin) error
	Unpin(ctx context.Context, pin *ConversationPin) error
	ListConversations(ctx context.Context, query ConversationPinListQuery) ([]*Conversation, error)
}

type ConversationPinTxRepo interface {
	DeleteByConversation(ctx context.Context, ref DeploymentRef, conversationID uuid.UUID) error
}

type ChatMessageRepo interface {
	data.AttachableTransactionalRepository[ChatMessageTxRepo]
	Get(ctx context.Context, ref DeploymentRef, id uuid.UUID) (*ChatMessage, error)
	// GetByTaskID returns the turn a task id already opened. At most one turn
	// ever has: the pair is unique within an environment.
	GetByTaskID(ctx context.Context, ref DeploymentRef, taskID string) (*ChatMessage, error)
	ListByConversation(
		ctx context.Context,
		conversationID uuid.UUID,
		firstID *uuid.UUID,
		statuses []string,
		limit int,
	) ([]*ChatMessage, error)
	// ListHistoryTurns pages the same way ListByConversation does, filtering on
	// no status, and reads back only what a run replays.
	ListHistoryTurns(
		ctx context.Context,
		conversationID uuid.UUID,
		before *uuid.UUID,
		limit int,
	) ([]ChatHistoryMessage, error)
	FirstByConversation(ctx context.Context, conversationID uuid.UUID) (*ChatMessage, error)
}

// ChatMessageTxRepo is available only inside a ChatMessageRepo transaction.
type ChatMessageTxRepo interface {
	Create(ctx context.Context, message *ChatMessage) error
	Commit(ctx context.Context, cmd ChatMessageCommitCmd) error
}

type BeginChatTurnCmd struct {
	ConversationID  *uuid.UUID
	ParentMessageID *uuid.UUID
	Query           string
	Inputs          map[string]any
	TaskID          string
}

type ChatHistoryMessage struct {
	ID              uuid.UUID
	ParentMessageID *uuid.UUID
	ChatHistoryTurn
}

type ChatHistoryTurn struct {
	Query  string
	Answer string
	Files  []ChatMessageFile
}

type ChatTurnContext struct {
	ConversationID uuid.UUID
	MessageID      uuid.UUID
	DialogueCount  int64
	History        []ChatHistoryTurn
	Variables      []ConversationVariable
}

// AssignedRevisionRef does not bind the message row, which carries no revision
// column; it only proves the assignment the runner reports once existed.
type CommitChatTurnCmd struct {
	AssignedRevisionRef
	MessageID       uuid.UUID
	Status          string
	Answer          string
	Error           *string
	TotalTokens     int64
	Usage           map[string]any
	Files           []ChatMessageFile
	VariableUpdates []ConversationVariable
}

func (cmd CommitChatTurnCmd) Validate() error {
	if cmd.AssignedRevisionRef.Validate() != nil ||
		cmd.MessageID == uuid.Nil ||
		len(cmd.VariableUpdates) > maxChatVariableUpdates {
		return ErrInvalidArgument
	}
	switch cmd.Status {
	case ChatMessageStatusNormal, ChatMessageStatusStopped, ChatMessageStatusError:
	default:
		return ErrInvalidArgument
	}
	for _, variable := range cmd.VariableUpdates {
		if variable.Name == "" {
			return ErrInvalidArgument
		}
	}
	return nil
}

// ChatTurnUsecase owns the conversation ledger a chatflow run reads and writes.
// It is driven from run admission rather than from the edge: a turn only ever
// begins and ends inside a run whose revision has already been fenced.
type ChatTurnUsecase struct {
	conversations ConversationRepo
	messages      ChatMessageRepo
	variables     ConversationVariableRepo
}

func NewChatTurnUsecase(
	conversations ConversationRepo,
	messages ChatMessageRepo,
	variables ConversationVariableRepo,
) *ChatTurnUsecase {
	return &ChatTurnUsecase{conversations: conversations, messages: messages, variables: variables}
}

// preparedChatTurn is a turn caught between admission's two halves: the
// conversation it belongs to and everything the run replays have been read,
// and the rows that record it have not been written.
type preparedChatTurn struct {
	ref                DeploymentRef
	subject            runSubject
	conversation       *Conversation
	isNewConversation  bool
	initialVariables   []*ConversationVariable
	cmd                BeginChatTurnCmd
	memoryMessageLimit *int
	chat               ChatTurnContext
}

// conversationSeed is what a new conversation starts from: the variables the
// DSL declares and the opening statement.
type conversationSeed struct {
	variables    []*ConversationVariable
	introduction string
}

func (t *preparedChatTurn) seed(seed conversationSeed) {
	t.initialVariables = seed.variables
	t.conversation.Introduction = seed.introduction
	t.chat.Variables = dereferenceVariables(seed.variables)
}

// prepare resolves the conversation this turn continues and reads back the
// history and the conversation variables the run replays. It writes nothing,
// so a run refused after it -- by a file grant it cannot mint, or by a
// revision it no longer serves -- leaves no open message row for the next
// turn's history.
func (uc *ChatTurnUsecase) prepare(
	ctx context.Context,
	deployment *Deployment,
	subject runSubject,
	cmd BeginChatTurnCmd,
	memoryMessageLimit *int,
) (*preparedChatTurn, error) {
	// from_end_user_id is what a conversation is owned by, so a subject too
	// long to store is refused rather than silently truncated into someone
	// else's identity.
	if len(subject.id) > maxConversationSubjectBytes {
		return nil, ErrInvalidArgument
	}
	ref := DeploymentRef{
		TenantID:      deployment.TenantID,
		AppID:         deployment.AppID,
		EnvironmentID: deployment.EnvironmentID,
	}
	if subject.channel == ChatChannelServiceAPI {
		parent := uuid.Nil
		cmd.ParentMessageID = &parent
	}
	existing, err := uc.messages.GetByTaskID(ctx, ref, cmd.TaskID)
	if err == nil {
		turn := &preparedChatTurn{ref: ref, subject: subject, cmd: cmd, memoryMessageLimit: memoryMessageLimit}
		if _, err := uc.rejoin(ctx, turn, existing); err != nil {
			return nil, err
		}
		return turn, nil
	}
	if !errors.Is(err, ErrChatMessageNotFound) {
		return nil, err
	}
	conversation, isNew, err := uc.resolveConversation(ctx, ref, deployment.ID, subject, cmd)
	if err != nil {
		return nil, err
	}
	turn := &preparedChatTurn{
		ref:                ref,
		subject:            subject,
		conversation:       conversation,
		isNewConversation:  isNew,
		cmd:                cmd,
		memoryMessageLimit: memoryMessageLimit,
		chat: ChatTurnContext{
			ConversationID: conversation.ID,
			DialogueCount:  1,
		},
	}
	if parent := cmd.ParentMessageID; parent != nil {
		if *parent == uuid.Nil {
			latest, err := uc.messages.ListByConversation(ctx, conversation.ID, nil, nil, 1)
			if err != nil {
				return nil, err
			}
			if len(latest) > 0 {
				turn.chat.DialogueCount = latest[0].DialogueCount + 1
			}
		} else {
			message, err := uc.messages.Get(ctx, ref, *parent)
			if err != nil {
				return nil, err
			}
			if message.ConversationID != conversation.ID {
				return nil, ErrChatMessageNotFound
			}
			turn.chat.DialogueCount = message.DialogueCount + 1
		}
	}
	if isNew {
		return turn, nil
	}
	if turn.chat.History, turn.chat.Variables, err = uc.replay(
		ctx, turn.ref, conversation.ID, nil, cmd.ParentMessageID, memoryMessageLimit,
	); err != nil {
		return nil, err
	}
	return turn, nil
}

// open records the turn prepare planned: the conversation when it is new, the
// dialogue it counts, and the message row the run's answer is written to. The writes
// share one transaction so a failed message row never leaves a conversation
// counting a turn that was never asked.
func (uc *ChatTurnUsecase) open(ctx context.Context, turn *preparedChatTurn) (*ChatTurnContext, error) {
	if turn.chat.MessageID != uuid.Nil {
		return &turn.chat, nil
	}
	now := timeNow()
	message := &ChatMessage{
		ID:              uuid.New(),
		ConversationID:  turn.conversation.ID,
		ParentMessageID: turn.cmd.ParentMessageID,
		DialogueCount:   turn.chat.DialogueCount,
		TenantID:        turn.ref.TenantID,
		AppID:           turn.ref.AppID,
		EnvironmentID:   turn.ref.EnvironmentID,
		Query:           turn.cmd.Query,
		Inputs:          turn.cmd.Inputs,
		TaskID:          turn.cmd.TaskID,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	err := data.WithTx3(ctx, uc.conversations, uc.messages, uc.variables, func(
		ctx context.Context,
		txConversations ConversationTxRepo,
		txMessages ChatMessageTxRepo,
		txVariables ConversationVariableTxRepo,
	) error {
		if turn.isNewConversation {
			if err := txConversations.Create(ctx, turn.conversation); err != nil {
				return err
			}
			for _, variable := range turn.initialVariables {
				variable.ConversationID = turn.conversation.ID
				variable.TenantID = turn.ref.TenantID
				variable.AppID = turn.ref.AppID
				variable.EnvironmentID = turn.ref.EnvironmentID
				variable.CreatedAt = now
				variable.UpdatedAt = now
			}
			if err := txVariables.Upsert(ctx, turn.initialVariables); err != nil {
				return err
			}
		}
		if err := txMessages.Create(ctx, message); err != nil {
			return err
		}
		return txConversations.TouchDialogue(ctx, turn.conversation.ID, now)
	})
	if errors.Is(err, ErrChatTurnAlreadyOpen) {
		existing, err := uc.messages.GetByTaskID(ctx, turn.ref, turn.cmd.TaskID)
		if err != nil {
			return nil, err
		}
		return uc.rejoin(ctx, turn, existing)
	}
	if err != nil {
		return nil, err
	}
	turn.chat.MessageID = message.ID
	return &turn.chat, nil
}

// rejoin answers a BeginRun the runner is retrying after losing the first
// response. The turn its task id already opened is the turn it gets: the same
// message row, the dialogue that row was already counted in, and a history
// that no longer replays its own question back at it.
func (uc *ChatTurnUsecase) rejoin(ctx context.Context, turn *preparedChatTurn, message *ChatMessage) (*ChatTurnContext, error) {
	if message.Status != ChatMessageStatusCreated {
		return nil, ErrChatMessageAlreadyCommitted
	}
	conversation, err := uc.conversations.Get(ctx, turn.ref, message.ConversationID)
	if err != nil {
		return nil, err
	}
	if !conversation.ownedBy(turn.subject) {
		return nil, ErrChatTurnAlreadyOpen
	}
	history, variables, err := uc.replay(ctx, turn.ref, conversation.ID, &message.ID, message.ParentMessageID, turn.memoryMessageLimit)
	if err != nil {
		return nil, err
	}
	turn.chat = ChatTurnContext{
		ConversationID: conversation.ID,
		MessageID:      message.ID,
		DialogueCount:  message.DialogueCount,
		History:        history,
		Variables:      variables,
	}
	return &turn.chat, nil
}

// replay reads what a run answers against: the turns before this one and the
// conversation variables they left behind.
func (uc *ChatTurnUsecase) replay(
	ctx context.Context,
	ref DeploymentRef,
	conversationID uuid.UUID,
	before *uuid.UUID,
	parentMessageID *uuid.UUID,
	memoryMessageLimit *int,
) ([]ChatHistoryTurn, []ConversationVariable, error) {
	history, err := uc.history(ctx, conversationID, before, parentMessageID, memoryMessageLimit)
	if err != nil {
		return nil, nil, err
	}
	variables, err := uc.variables.ListByConversation(ctx, ref, conversationID)
	if err != nil {
		return nil, nil, err
	}
	return history, dereferenceVariables(variables), nil
}

// resolveConversation returns either the caller's own existing conversation or
// a new unsaved one. A conversation that belongs to another subject is reported
// missing rather than forbidden, so a probing caller learns nothing about it.
func (uc *ChatTurnUsecase) resolveConversation(
	ctx context.Context,
	ref DeploymentRef,
	deploymentID uuid.UUID,
	subject runSubject,
	cmd BeginChatTurnCmd,
) (*Conversation, bool, error) {
	if cmd.ConversationID == nil {
		now := timeNow()
		return &Conversation{
			ID:              uuid.New(),
			TenantID:        ref.TenantID,
			AppID:           ref.AppID,
			EnvironmentID:   ref.EnvironmentID,
			DeploymentID:    deploymentID,
			Name:            initialConversationName(cmd.Query),
			Inputs:          cmd.Inputs,
			FromEndUserID:   subject.id,
			FromSubjectType: string(subject.principalType),
			FromChannel:     subject.channel,
			CreatedAt:       now,
			UpdatedAt:       now,
		}, true, nil
	}
	conversation, err := uc.conversations.Get(ctx, ref, *cmd.ConversationID)
	if err != nil {
		return nil, false, err
	}
	if !conversation.ownedBy(subject) {
		return nil, false, ErrConversationNotFound
	}
	return conversation, false, nil
}

// Dify applies the window before selecting a thread. The current unanswered
// message occupies one slot even though admission has not inserted it yet.
func (uc *ChatTurnUsecase) history(
	ctx context.Context,
	conversationID uuid.UUID,
	before *uuid.UUID,
	parentMessageID *uuid.UUID,
	memoryMessageLimit *int,
) ([]ChatHistoryTurn, error) {
	if parentMessageID == nil {
		return nil, nil
	}
	limit := maxMemoryMessageLimit
	if memoryMessageLimit != nil {
		limit = *memoryMessageLimit
	}
	limit = max(limit-1, 0)
	if limit == 0 {
		return nil, nil
	}
	turns, err := uc.messages.ListHistoryTurns(ctx, conversationID, before, limit)
	if err != nil {
		return nil, err
	}
	var history []ChatHistoryTurn
	parent := parentMessageID
	for _, message := range turns {
		if parent == nil {
			break
		}
		if *parent != uuid.Nil && message.ID != *parent {
			continue
		}
		history = append(history, message.ChatHistoryTurn)
		parent = message.ParentMessageID
	}
	slices.Reverse(history)
	return history, nil
}

// commit closes the turn cmd names. The ref carries the ownership check: a
// message another deployment owns reads as one that is not there.
func (uc *ChatTurnUsecase) commit(ctx context.Context, ref DeploymentRef, cmd CommitChatTurnCmd) error {
	message, err := uc.messages.Get(ctx, ref, cmd.MessageID)
	if err != nil {
		return err
	}
	now := timeNow()
	updates := lastVariableUpdates(cmd.VariableUpdates)
	variables := make([]*ConversationVariable, len(updates))
	for i, update := range updates {
		variables[i] = &ConversationVariable{
			ConversationID: message.ConversationID,
			TenantID:       message.TenantID,
			AppID:          message.AppID,
			EnvironmentID:  message.EnvironmentID,
			Name:           update.Name,
			ValueType:      update.ValueType,
			Data:           update.Data,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
	}
	err = data.WithTx3(ctx, uc.messages, uc.conversations, uc.variables, func(
		ctx context.Context,
		txMessages ChatMessageTxRepo,
		txConversations ConversationTxRepo,
		txVariables ConversationVariableTxRepo,
	) error {
		if err := txMessages.Commit(ctx, ChatMessageCommitCmd{
			ID:          cmd.MessageID,
			Status:      cmd.Status,
			Answer:      cmd.Answer,
			Error:       cmd.Error,
			TotalTokens: cmd.TotalTokens,
			Usage:       cmd.Usage,
			Files:       cmd.Files,
			UpdatedAt:   now,
		}); err != nil {
			return err
		}
		if err := txVariables.Upsert(ctx, variables); err != nil {
			return err
		}
		return txConversations.Touch(ctx, message.ConversationID, now)
	})
	// The runner only ever retries a turn whose response it lost, so a message
	// that is already committed is the retry succeeding, not a conflict.
	if errors.Is(err, ErrChatMessageAlreadyCommitted) {
		return nil
	}
	return err
}

// lastVariableUpdates keeps one update per name, the last value the run
// reported: one upsert statement may not update the same row twice.
func lastVariableUpdates(updates []ConversationVariable) []ConversationVariable {
	if len(updates) < 2 {
		return updates
	}
	positions := make(map[string]int, len(updates))
	out := make([]ConversationVariable, 0, len(updates))
	for _, update := range updates {
		if position, seen := positions[update.Name]; seen {
			out[position] = update
			continue
		}
		positions[update.Name] = len(out)
		out = append(out, update)
	}
	return out
}

func dereferenceVariables(variables []*ConversationVariable) []ConversationVariable {
	if len(variables) == 0 {
		return nil
	}
	out := make([]ConversationVariable, len(variables))
	for i, variable := range variables {
		out[i] = *variable
	}
	return out
}

const initialConversationNameRunes = 20

func initialConversationName(query string) string {
	runes := []rune(query)
	if len(runes) <= initialConversationNameRunes {
		return query
	}
	return string(runes[:initialConversationNameRunes]) + "…"
}

// truncateBytes cuts on a rune boundary, so a name shortened to fit its
// column is never left holding half a character.
func truncateBytes(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut]
}
