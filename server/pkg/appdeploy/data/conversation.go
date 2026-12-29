package data

import (
	"context"
	"fmt"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entchatmessage "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/chatmessage"
	entconversation "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/conversation"
	entconversationvariable "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/conversationvariable"
	entpin "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/pinnedconversation"
)

var _ biz.ConversationRepo = (*conversationRepo)(nil)
var _ basedata.AttachableTransactionalRepository[biz.ConversationTxRepo] = (*conversationRepo)(nil)

type conversationRepo struct {
	client      *enterprise_ent.Client
	transaction basedata.Transaction
}

func NewConversationRepo(enterpriseClient basedata.EnterpriseClient) *conversationRepo {
	return &conversationRepo{client: (*enterprise_ent.Client)(enterpriseClient)}
}

func (r *conversationRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.ConversationTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("start conversation transaction: %w", err)
	}
	return &conversationRepo{client: tx.Client(), transaction: tx}, nil
}

func (r *conversationRepo) GetTx() basedata.Transaction { return r.transaction }

func (r *conversationRepo) Unwrap() biz.ConversationTxRepo { return r }

func (r *conversationRepo) AttachTx(
	tx basedata.Transaction,
) (basedata.AttachableTransactionalRepository[biz.ConversationTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	return basedata.AttachEntTx(tx, func(entTx *enterprise_ent.Tx) biz.ConversationTxRepo {
		return &conversationRepo{client: entTx.Client(), transaction: entTx}
	})
}

func (r *conversationRepo) Create(ctx context.Context, c *biz.Conversation) error {
	if c == nil || c.ID == uuid.Nil || c.DeploymentID == uuid.Nil {
		return biz.ErrInvalidArgument
	}
	if err := (biz.DeploymentRef{TenantID: c.TenantID, AppID: c.AppID, EnvironmentID: c.EnvironmentID}).Validate(); err != nil {
		return err
	}
	err := r.client.Conversation.Create().
		SetID(c.ID).
		SetTenantID(c.TenantID).
		SetAppID(c.AppID).
		SetEnvironmentID(c.EnvironmentID).
		SetDeploymentID(c.DeploymentID).
		SetName(c.Name).
		SetIntroduction(c.Introduction).
		SetInputs(nonNilMap(c.Inputs)).
		SetFromEndUserID(c.FromEndUserID).
		SetFromSubjectType(c.FromSubjectType).
		SetFromChannel(entconversation.FromChannel(c.FromChannel)).
		SetDialogueCount(c.DialogueCount).
		SetIsDeleted(c.IsDeleted).
		SetCreatedAt(c.CreatedAt).
		SetUpdatedAt(c.UpdatedAt).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("create conversation: %w", err)
	}
	return nil
}

func (r *conversationRepo) Get(ctx context.Context, ref biz.DeploymentRef, id uuid.UUID) (*biz.Conversation, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	row, err := r.client.Conversation.Query().
		Where(
			entconversation.ID(id),
			entconversation.TenantID(ref.TenantID),
			entconversation.AppID(ref.AppID),
			entconversation.EnvironmentID(ref.EnvironmentID),
		).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrConversationNotFound
		}
		return nil, fmt.Errorf("get conversation: %w", err)
	}
	return toConversation(row), nil
}

func (r *conversationRepo) List(ctx context.Context, q biz.ConversationListQuery) ([]*biz.Conversation, error) {
	if err := q.Ref.Validate(); err != nil {
		return nil, err
	}
	if q.Limit <= 0 {
		return nil, biz.ErrInvalidArgument
	}
	if q.SortBy == "" {
		q.SortBy = biz.ConversationSortUpdatedAtDesc
	}
	if !q.SortBy.Valid() {
		return nil, biz.ErrInvalidArgument
	}
	query := r.client.Conversation.Query().
		Where(
			entconversation.TenantID(q.Ref.TenantID),
			entconversation.AppID(q.Ref.AppID),
			entconversation.EnvironmentID(q.Ref.EnvironmentID),
			entconversation.FromEndUserID(q.FromEndUserID),
			entconversation.FromSubjectType(q.FromSubjectType),
			entconversation.IsDeleted(false),
		)
	if q.ExcludePinned {
		query = query.Where(func(conversations *entsql.Selector) {
			pins := entsql.Table(entpin.Table)
			conversations.Where(entsql.NotExists(
				entsql.Select(pins.C(entpin.FieldID)).
					From(pins).
					Where(entsql.And(
						entsql.ColumnsEQ(pins.C(entpin.FieldConversationID), conversations.C(entconversation.FieldID)),
						entsql.EQ(pins.C(entpin.FieldTenantID), q.Ref.TenantID),
						entsql.EQ(pins.C(entpin.FieldAppID), q.Ref.AppID),
						entsql.EQ(pins.C(entpin.FieldEnvironmentID), q.Ref.EnvironmentID),
						entsql.EQ(pins.C(entpin.FieldFromEndUserID), q.FromEndUserID),
						entsql.EQ(pins.C(entpin.FieldFromSubjectType), q.FromSubjectType),
					)),
			))
		})
	}
	if q.Before != nil {
		boundary, err := query.Clone().Where(entconversation.ID(*q.Before)).Only(ctx)
		if err != nil {
			if basedata.IsNotFound(err) {
				return nil, biz.ErrConversationNotFound
			}
			return nil, fmt.Errorf("resolve conversation list cursor: %w", err)
		}
		switch q.SortBy {
		case biz.ConversationSortCreatedAtAsc:
			query = query.Where(entconversation.Or(
				entconversation.CreatedAtGT(boundary.CreatedAt),
				entconversation.And(entconversation.CreatedAtEQ(boundary.CreatedAt), entconversation.IDGT(boundary.ID)),
			))
		case biz.ConversationSortCreatedAtDesc:
			query = query.Where(entconversation.Or(
				entconversation.CreatedAtLT(boundary.CreatedAt),
				entconversation.And(entconversation.CreatedAtEQ(boundary.CreatedAt), entconversation.IDLT(boundary.ID)),
			))
		case biz.ConversationSortUpdatedAtAsc:
			query = query.Where(entconversation.Or(
				entconversation.UpdatedAtGT(boundary.UpdatedAt),
				entconversation.And(entconversation.UpdatedAtEQ(boundary.UpdatedAt), entconversation.IDGT(boundary.ID)),
			))
		case biz.ConversationSortUpdatedAtDesc:
			query = query.Where(entconversation.Or(
				entconversation.UpdatedAtLT(boundary.UpdatedAt),
				entconversation.And(entconversation.UpdatedAtEQ(boundary.UpdatedAt), entconversation.IDLT(boundary.ID)),
			))
		}
	}
	var order []entconversation.OrderOption
	switch q.SortBy {
	case biz.ConversationSortCreatedAtAsc:
		order = []entconversation.OrderOption{
			enterprise_ent.Asc(entconversation.FieldCreatedAt), enterprise_ent.Asc(entconversation.FieldID),
		}
	case biz.ConversationSortCreatedAtDesc:
		order = []entconversation.OrderOption{
			enterprise_ent.Desc(entconversation.FieldCreatedAt), enterprise_ent.Desc(entconversation.FieldID),
		}
	case biz.ConversationSortUpdatedAtAsc:
		order = []entconversation.OrderOption{
			enterprise_ent.Asc(entconversation.FieldUpdatedAt), enterprise_ent.Asc(entconversation.FieldID),
		}
	case biz.ConversationSortUpdatedAtDesc:
		order = []entconversation.OrderOption{
			enterprise_ent.Desc(entconversation.FieldUpdatedAt), enterprise_ent.Desc(entconversation.FieldID),
		}
	}
	rows, err := query.
		Order(order...).
		Limit(q.Limit).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	return toConversations(rows), nil
}

func (r *conversationRepo) Rename(ctx context.Context, ref biz.DeploymentRef, id uuid.UUID, name string, updatedAt time.Time) error {
	if err := ref.Validate(); err != nil {
		return err
	}
	n, err := r.client.Conversation.Update().
		Where(
			entconversation.ID(id),
			entconversation.TenantID(ref.TenantID),
			entconversation.AppID(ref.AppID),
			entconversation.EnvironmentID(ref.EnvironmentID),
		).
		SetName(name).
		SetUpdatedAt(updatedAt).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("rename conversation: %w", err)
	}
	if n == 0 {
		return biz.ErrConversationNotFound
	}
	return nil
}

func (r *conversationRepo) SoftDelete(ctx context.Context, ref biz.DeploymentRef, id uuid.UUID, updatedAt time.Time) error {
	if err := ref.Validate(); err != nil {
		return err
	}
	n, err := r.client.Conversation.Update().
		Where(
			entconversation.ID(id),
			entconversation.TenantID(ref.TenantID),
			entconversation.AppID(ref.AppID),
			entconversation.EnvironmentID(ref.EnvironmentID),
		).
		SetIsDeleted(true).
		SetUpdatedAt(updatedAt).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("soft delete conversation: %w", err)
	}
	if n == 0 {
		return biz.ErrConversationNotFound
	}
	return nil
}

// TouchDialogue increments dialogue_count in a single atomic UPDATE so
// concurrent turns on the same conversation never lose an increment to a
// read-modify-write race.
func (r *conversationRepo) TouchDialogue(ctx context.Context, id uuid.UUID, updatedAt time.Time) error {
	n, err := r.client.Conversation.Update().
		Where(entconversation.ID(id)).
		AddDialogueCount(1).
		SetUpdatedAt(updatedAt).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("touch conversation dialogue: %w", err)
	}
	if n == 0 {
		return biz.ErrConversationNotFound
	}
	return nil
}

// Touch moves a conversation up the sidebar's recently-active order without
// counting a turn against it.
func (r *conversationRepo) Touch(ctx context.Context, id uuid.UUID, updatedAt time.Time) error {
	n, err := r.client.Conversation.Update().
		Where(entconversation.ID(id)).
		SetUpdatedAt(updatedAt).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("touch conversation: %w", err)
	}
	if n == 0 {
		return biz.ErrConversationNotFound
	}
	return nil
}

func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func toConversation(row *enterprise_ent.Conversation) *biz.Conversation {
	return &biz.Conversation{
		ID:              row.ID,
		TenantID:        row.TenantID,
		AppID:           row.AppID,
		EnvironmentID:   row.EnvironmentID,
		DeploymentID:    row.DeploymentID,
		Name:            row.Name,
		Introduction:    row.Introduction,
		Inputs:          row.Inputs,
		FromEndUserID:   row.FromEndUserID,
		FromSubjectType: row.FromSubjectType,
		FromChannel:     string(row.FromChannel),
		DialogueCount:   row.DialogueCount,
		IsDeleted:       row.IsDeleted,
		CreatedAt:       row.CreatedAt.UTC(),
		UpdatedAt:       row.UpdatedAt.UTC(),
	}
}

func toConversations(rows []*enterprise_ent.Conversation) []*biz.Conversation {
	out := make([]*biz.Conversation, len(rows))
	for i, row := range rows {
		out[i] = toConversation(row)
	}
	return out
}

func deleteChatRowsByEnvironment(ctx context.Context, client *enterprise_ent.Client, environmentID uuid.UUID) error {
	if _, err := client.PinnedConversation.Delete().
		Where(entpin.EnvironmentID(environmentID)).
		Exec(ctx); err != nil {
		return fmt.Errorf("delete environment conversation pins: %w", err)
	}
	if _, err := client.ChatMessage.Delete().
		Where(entchatmessage.EnvironmentID(environmentID)).
		Exec(ctx); err != nil {
		return fmt.Errorf("delete environment chat messages: %w", err)
	}
	if _, err := client.ConversationVariable.Delete().
		Where(entconversationvariable.EnvironmentID(environmentID)).
		Exec(ctx); err != nil {
		return fmt.Errorf("delete environment conversation variables: %w", err)
	}
	if _, err := client.Conversation.Delete().
		Where(entconversation.EnvironmentID(environmentID)).
		Exec(ctx); err != nil {
		return fmt.Errorf("delete environment conversations: %w", err)
	}
	return nil
}

func deleteChatRowsByOwner(
	ctx context.Context,
	client *enterprise_ent.Client,
	tenantID uuid.UUID,
	appID *uuid.UUID,
) error {
	pins := client.PinnedConversation.Delete().Where(entpin.TenantID(tenantID))
	messages := client.ChatMessage.Delete().Where(entchatmessage.TenantID(tenantID))
	variables := client.ConversationVariable.Delete().Where(entconversationvariable.TenantID(tenantID))
	conversations := client.Conversation.Delete().Where(entconversation.TenantID(tenantID))
	if appID != nil {
		pins.Where(entpin.AppID(*appID))
		messages.Where(entchatmessage.AppID(*appID))
		variables.Where(entconversationvariable.AppID(*appID))
		conversations.Where(entconversation.AppID(*appID))
	}
	if _, err := pins.Exec(ctx); err != nil {
		return fmt.Errorf("delete owner conversation pins: %w", err)
	}
	if _, err := messages.Exec(ctx); err != nil {
		return fmt.Errorf("delete owner chat messages: %w", err)
	}
	if _, err := variables.Exec(ctx); err != nil {
		return fmt.Errorf("delete owner conversation variables: %w", err)
	}
	if _, err := conversations.Exec(ctx); err != nil {
		return fmt.Errorf("delete owner conversations: %w", err)
	}
	return nil
}
