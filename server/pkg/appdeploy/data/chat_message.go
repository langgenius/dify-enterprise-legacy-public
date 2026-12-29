package data

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entchatmessage "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/chatmessage"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/schema"
)

var _ biz.ChatMessageRepo = (*chatMessageRepo)(nil)
var _ basedata.AttachableTransactionalRepository[biz.ChatMessageTxRepo] = (*chatMessageRepo)(nil)

type chatMessageRepo struct {
	client      *enterprise_ent.Client
	transaction basedata.Transaction
}

func NewChatMessageRepo(enterpriseClient basedata.EnterpriseClient) *chatMessageRepo {
	return &chatMessageRepo{client: (*enterprise_ent.Client)(enterpriseClient)}
}

func (r *chatMessageRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.ChatMessageTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("start chat message transaction: %w", err)
	}
	return &chatMessageRepo{client: tx.Client(), transaction: tx}, nil
}

func (r *chatMessageRepo) GetTx() basedata.Transaction { return r.transaction }

func (r *chatMessageRepo) Unwrap() biz.ChatMessageTxRepo { return r }

func (r *chatMessageRepo) AttachTx(
	tx basedata.Transaction,
) (basedata.AttachableTransactionalRepository[biz.ChatMessageTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	return basedata.AttachEntTx(tx, func(entTx *enterprise_ent.Tx) biz.ChatMessageTxRepo {
		return &chatMessageRepo{client: entTx.Client(), transaction: entTx}
	})
}

func (r *chatMessageRepo) Create(ctx context.Context, m *biz.ChatMessage) error {
	if m == nil || m.ID == uuid.Nil || m.ConversationID == uuid.Nil {
		return biz.ErrInvalidArgument
	}
	if err := (biz.DeploymentRef{TenantID: m.TenantID, AppID: m.AppID, EnvironmentID: m.EnvironmentID}).Validate(); err != nil {
		return err
	}
	err := r.client.ChatMessage.Create().
		SetID(m.ID).
		SetConversationID(m.ConversationID).
		SetNillableParentMessageID(m.ParentMessageID).
		SetDialogueCount(m.DialogueCount).
		SetTenantID(m.TenantID).
		SetAppID(m.AppID).
		SetEnvironmentID(m.EnvironmentID).
		SetQuery(m.Query).
		SetInputs(nonNilMap(m.Inputs)).
		SetStatus(entchatmessage.StatusCreated).
		SetTaskID(m.TaskID).
		SetCreatedAt(m.CreatedAt).
		SetUpdatedAt(m.UpdatedAt).
		Exec(ctx)
	if err != nil {
		// (environment_id, task_id) is the table's only unique pair besides the
		// primary key, and the key is drawn fresh for every row.
		if enterprise_ent.IsConstraintError(err) {
			return biz.ErrChatTurnAlreadyOpen
		}
		return fmt.Errorf("create chat message: %w", err)
	}
	return nil
}

func (r *chatMessageRepo) GetByTaskID(
	ctx context.Context,
	ref biz.DeploymentRef,
	taskID string,
) (*biz.ChatMessage, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	if taskID == "" {
		return nil, biz.ErrInvalidArgument
	}
	row, err := r.client.ChatMessage.Query().
		Where(
			entchatmessage.TaskID(taskID),
			entchatmessage.TenantID(ref.TenantID),
			entchatmessage.AppID(ref.AppID),
			entchatmessage.EnvironmentID(ref.EnvironmentID),
		).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrChatMessageNotFound
		}
		return nil, fmt.Errorf("get chat message by task: %w", err)
	}
	return toChatMessage(row), nil
}

func (r *chatMessageRepo) Get(ctx context.Context, ref biz.DeploymentRef, id uuid.UUID) (*biz.ChatMessage, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	row, err := r.client.ChatMessage.Query().
		Where(
			entchatmessage.ID(id),
			entchatmessage.TenantID(ref.TenantID),
			entchatmessage.AppID(ref.AppID),
			entchatmessage.EnvironmentID(ref.EnvironmentID),
		).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrChatMessageNotFound
		}
		return nil, fmt.Errorf("get chat message: %w", err)
	}
	return toChatMessage(row), nil
}

// Commit transitions a message from created to its terminal status exactly
// once. The guarded UPDATE only ever matches a still-created row, so a
// second Commit call (a retried terminal path, for instance) reports
// biz.ErrChatMessageAlreadyCommitted instead of clobbering the first answer.
func (r *chatMessageRepo) Commit(ctx context.Context, cmd biz.ChatMessageCommitCmd) error {
	if cmd.ID == uuid.Nil || cmd.Status == "" || cmd.Status == biz.ChatMessageStatusCreated {
		return biz.ErrInvalidArgument
	}
	update := r.client.ChatMessage.Update().
		Where(entchatmessage.ID(cmd.ID), entchatmessage.StatusEQ(entchatmessage.StatusCreated)).
		SetStatus(entchatmessage.Status(cmd.Status)).
		SetAnswer(cmd.Answer).
		SetTotalTokens(cmd.TotalTokens).
		SetUpdatedAt(cmd.UpdatedAt)
	if cmd.Error != nil {
		update.SetError(*cmd.Error)
	}
	if cmd.Usage != nil {
		update.SetUsage(cmd.Usage)
	}
	if cmd.MessageMetadata != nil {
		update.SetMessageMetadata(cmd.MessageMetadata)
	}
	if cmd.Files != nil {
		update.SetFiles(toSchemaChatMessageFiles(cmd.Files))
	}
	n, err := update.Save(ctx)
	if err != nil {
		return fmt.Errorf("commit chat message: %w", err)
	}
	if n != 0 {
		return nil
	}
	return r.classifyCommitConflict(ctx, cmd.ID)
}

func (r *chatMessageRepo) classifyCommitConflict(ctx context.Context, id uuid.UUID) error {
	row, err := r.client.ChatMessage.Get(ctx, id)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrChatMessageNotFound
		}
		return fmt.Errorf("get chat message: %w", err)
	}
	if row.Status != entchatmessage.StatusCreated {
		return biz.ErrChatMessageAlreadyCommitted
	}
	return fmt.Errorf("commit chat message: unexpected state")
}

// ListByConversation pages a conversation's messages newest-first on (created_at,
// id), the same shape as dify's first_id cursor: firstID names the oldest
// message the caller already has, and the page returned is the messages
// strictly before it. A nil firstID starts from the newest message. statuses
// restricts to the given statuses when non-empty.
func (r *chatMessageRepo) ListByConversation(
	ctx context.Context,
	conversationID uuid.UUID,
	firstID *uuid.UUID,
	statuses []string,
	limit int,
) ([]*biz.ChatMessage, error) {
	if limit <= 0 {
		return nil, biz.ErrInvalidArgument
	}
	query := r.client.ChatMessage.Query().Where(entchatmessage.ConversationID(conversationID))
	if len(statuses) > 0 {
		values := make([]entchatmessage.Status, len(statuses))
		for i, s := range statuses {
			values[i] = entchatmessage.Status(s)
		}
		query = query.Where(entchatmessage.StatusIn(values...))
	}
	query, err := r.beforeCursor(ctx, query, conversationID, firstID)
	if err != nil {
		return nil, err
	}
	rows, err := query.
		Order(enterprise_ent.Desc(entchatmessage.FieldCreatedAt), enterprise_ent.Desc(entchatmessage.FieldID)).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list chat message history: %w", err)
	}
	return toChatMessages(rows), nil
}

func (r *chatMessageRepo) ListHistoryTurns(
	ctx context.Context,
	conversationID uuid.UUID,
	before *uuid.UUID,
	limit int,
) ([]biz.ChatHistoryMessage, error) {
	if limit <= 0 {
		return nil, biz.ErrInvalidArgument
	}
	query, err := r.beforeCursor(
		ctx,
		r.client.ChatMessage.Query().Where(entchatmessage.ConversationID(conversationID)),
		conversationID,
		before,
	)
	if err != nil {
		return nil, err
	}
	rows, err := query.
		Order(enterprise_ent.Desc(entchatmessage.FieldCreatedAt), enterprise_ent.Desc(entchatmessage.FieldID)).
		Limit(limit).
		Select(
			entchatmessage.FieldID,
			entchatmessage.FieldParentMessageID,
			entchatmessage.FieldQuery,
			entchatmessage.FieldAnswer,
			entchatmessage.FieldFiles,
			entchatmessage.FieldCreatedAt,
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list chat history turns: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	turns := make([]biz.ChatHistoryMessage, len(rows))
	for i, row := range rows {
		turns[i] = biz.ChatHistoryMessage{
			ID: row.ID, ParentMessageID: row.ParentMessageID,
			ChatHistoryTurn: biz.ChatHistoryTurn{
				Query: row.Query, Answer: row.Answer, Files: fromSchemaChatMessageFiles(row.Files),
			},
		}
	}
	return turns, nil
}

func (r *chatMessageRepo) beforeCursor(
	ctx context.Context,
	query *enterprise_ent.ChatMessageQuery,
	conversationID uuid.UUID,
	firstID *uuid.UUID,
) (*enterprise_ent.ChatMessageQuery, error) {
	if firstID == nil {
		return query, nil
	}
	boundary, err := r.client.ChatMessage.Query().
		Where(entchatmessage.ID(*firstID), entchatmessage.ConversationID(conversationID)).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrChatMessageNotFound
		}
		return nil, fmt.Errorf("resolve chat message history cursor: %w", err)
	}
	return query.Where(entchatmessage.Or(
		entchatmessage.CreatedAtLT(boundary.CreatedAt),
		entchatmessage.And(
			entchatmessage.CreatedAtEQ(boundary.CreatedAt),
			entchatmessage.IDLT(boundary.ID),
		),
	)), nil
}

// FirstByConversation returns the turn a conversation opened with, which is
// what an auto-generated conversation name is derived from.
func (r *chatMessageRepo) FirstByConversation(ctx context.Context, conversationID uuid.UUID) (*biz.ChatMessage, error) {
	row, err := r.client.ChatMessage.Query().
		Where(entchatmessage.ConversationID(conversationID)).
		Order(enterprise_ent.Asc(entchatmessage.FieldCreatedAt), enterprise_ent.Asc(entchatmessage.FieldID)).
		First(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrChatMessageNotFound
		}
		return nil, fmt.Errorf("get first chat message: %w", err)
	}
	return toChatMessage(row), nil
}

func toSchemaChatMessageFiles(files []biz.ChatMessageFile) []schema.ChatMessageFile {
	if files == nil {
		return nil
	}
	out := make([]schema.ChatMessageFile, len(files))
	for i, f := range files {
		out[i] = schema.ChatMessageFile{
			FileID:    f.FileID,
			Kind:      f.Kind,
			Name:      f.Name,
			Size:      f.Size,
			MIMEType:  f.MIMEType,
			Extension: f.Extension,
			BelongsTo: f.BelongsTo,
		}
	}
	return out
}

func fromSchemaChatMessageFiles(files []schema.ChatMessageFile) []biz.ChatMessageFile {
	if files == nil {
		return nil
	}
	out := make([]biz.ChatMessageFile, len(files))
	for i, f := range files {
		out[i] = biz.ChatMessageFile{
			FileID:    f.FileID,
			Kind:      f.Kind,
			Name:      f.Name,
			Size:      f.Size,
			MIMEType:  f.MIMEType,
			Extension: f.Extension,
			BelongsTo: f.BelongsTo,
		}
	}
	return out
}

func toChatMessage(row *enterprise_ent.ChatMessage) *biz.ChatMessage {
	return &biz.ChatMessage{
		ID:              row.ID,
		ConversationID:  row.ConversationID,
		ParentMessageID: row.ParentMessageID,
		DialogueCount:   row.DialogueCount,
		TenantID:        row.TenantID,
		AppID:           row.AppID,
		EnvironmentID:   row.EnvironmentID,
		Query:           row.Query,
		Inputs:          row.Inputs,
		Answer:          row.Answer,
		Status:          string(row.Status),
		Error:           row.Error,
		TotalTokens:     row.TotalTokens,
		Usage:           row.Usage,
		MessageMetadata: row.MessageMetadata,
		Files:           fromSchemaChatMessageFiles(row.Files),
		TaskID:          row.TaskID,
		CreatedAt:       row.CreatedAt.UTC(),
		UpdatedAt:       row.UpdatedAt.UTC(),
	}
}

func toChatMessages(rows []*enterprise_ent.ChatMessage) []*biz.ChatMessage {
	out := make([]*biz.ChatMessage, len(rows))
	for i, row := range rows {
		out[i] = toChatMessage(row)
	}
	return out
}
