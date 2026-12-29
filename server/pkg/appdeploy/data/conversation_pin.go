package data

import (
	"context"
	"fmt"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entconversation "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/conversation"
	entpin "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/pinnedconversation"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
)

var _ biz.ConversationPinRepo = (*conversationPinRepo)(nil)

type conversationPinRepo struct {
	client      *enterprise_ent.Client
	transaction basedata.Transaction
}

func NewConversationPinRepo(client basedata.EnterpriseClient) *conversationPinRepo {
	return &conversationPinRepo{client: (*enterprise_ent.Client)(client)}
}

func (r *conversationPinRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.ConversationPinTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("start conversation pin transaction: %w", err)
	}
	return &conversationPinRepo{client: tx.Client(), transaction: tx}, nil
}

func (r *conversationPinRepo) GetTx() basedata.Transaction { return r.transaction }

func (r *conversationPinRepo) Unwrap() biz.ConversationPinTxRepo { return r }

func (r *conversationPinRepo) AttachTx(
	tx basedata.Transaction,
) (basedata.AttachableTransactionalRepository[biz.ConversationPinTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	return basedata.AttachEntTx(tx, func(entTx *enterprise_ent.Tx) biz.ConversationPinTxRepo {
		return &conversationPinRepo{client: entTx.Client(), transaction: entTx}
	})
}

func (r *conversationPinRepo) Pin(ctx context.Context, pin *biz.ConversationPin) error {
	if err := validateConversationPin(pin); err != nil {
		return err
	}
	create := r.client.PinnedConversation.Create().
		SetID(pin.ID).
		SetTenantID(pin.TenantID).
		SetAppID(pin.AppID).
		SetEnvironmentID(pin.EnvironmentID).
		SetConversationID(pin.ConversationID).
		SetFromEndUserID(pin.FromEndUserID).
		SetFromSubjectType(pin.FromSubjectType).
		SetCreatedAt(pin.CreatedAt)
	err := r.client.PinnedConversation.CreateBulk(create).
		OnConflictColumns(
			entpin.FieldTenantID,
			entpin.FieldAppID,
			entpin.FieldEnvironmentID,
			entpin.FieldConversationID,
			entpin.FieldFromEndUserID,
			entpin.FieldFromSubjectType,
		).
		DoNothing().
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("pin conversation: %w", err)
	}
	return nil
}

func (r *conversationPinRepo) Unpin(ctx context.Context, pin *biz.ConversationPin) error {
	if err := validateConversationPin(pin); err != nil {
		return err
	}
	_, err := r.client.PinnedConversation.Delete().Where(pinPredicates(pin)...).Exec(ctx)
	if err != nil {
		return fmt.Errorf("unpin conversation: %w", err)
	}
	return nil
}

func (r *conversationPinRepo) DeleteByConversation(
	ctx context.Context,
	ref biz.DeploymentRef,
	conversationID uuid.UUID,
) error {
	if err := ref.Validate(); err != nil {
		return err
	}
	_, err := r.client.PinnedConversation.Delete().Where(
		entpin.TenantID(ref.TenantID),
		entpin.AppID(ref.AppID),
		entpin.EnvironmentID(ref.EnvironmentID),
		entpin.ConversationID(conversationID),
	).Exec(ctx)
	if err != nil {
		return fmt.Errorf("delete conversation pins: %w", err)
	}
	return nil
}

func (r *conversationPinRepo) ListConversations(
	ctx context.Context,
	q biz.ConversationPinListQuery,
) ([]*biz.Conversation, error) {
	if err := q.Ref.Validate(); err != nil {
		return nil, err
	}
	if q.Limit <= 0 {
		return nil, biz.ErrInvalidArgument
	}
	query := r.client.PinnedConversation.Query().Where(
		entpin.TenantID(q.Ref.TenantID),
		entpin.AppID(q.Ref.AppID),
		entpin.EnvironmentID(q.Ref.EnvironmentID),
		entpin.FromEndUserID(q.FromEndUserID),
		entpin.FromSubjectType(q.FromSubjectType),
		activePinnedConversation(q),
	)
	if q.Before != nil {
		boundary, err := r.client.PinnedConversation.Query().Where(
			entpin.TenantID(q.Ref.TenantID),
			entpin.AppID(q.Ref.AppID),
			entpin.EnvironmentID(q.Ref.EnvironmentID),
			entpin.ConversationID(*q.Before),
			entpin.FromEndUserID(q.FromEndUserID),
			entpin.FromSubjectType(q.FromSubjectType),
		).Only(ctx)
		if err != nil {
			if basedata.IsNotFound(err) {
				return nil, biz.ErrConversationNotFound
			}
			return nil, fmt.Errorf("resolve pinned conversation list cursor: %w", err)
		}
		query = query.Where(entpin.Or(
			entpin.CreatedAtLT(boundary.CreatedAt),
			entpin.And(entpin.CreatedAtEQ(boundary.CreatedAt), entpin.IDLT(boundary.ID)),
		))
	}
	pins, err := query.
		Order(enterprise_ent.Desc(entpin.FieldCreatedAt), enterprise_ent.Desc(entpin.FieldID)).
		Limit(q.Limit).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list pinned conversations: %w", err)
	}
	if len(pins) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, len(pins))
	for i, pin := range pins {
		ids[i] = pin.ConversationID
	}
	rows, err := r.client.Conversation.Query().Where(
		entconversation.IDIn(ids...),
		entconversation.TenantID(q.Ref.TenantID),
		entconversation.AppID(q.Ref.AppID),
		entconversation.EnvironmentID(q.Ref.EnvironmentID),
		entconversation.FromEndUserID(q.FromEndUserID),
		entconversation.FromSubjectType(q.FromSubjectType),
		entconversation.IsDeleted(false),
	).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("load pinned conversations: %w", err)
	}
	byID := make(map[uuid.UUID]*biz.Conversation, len(rows))
	for _, row := range rows {
		byID[row.ID] = toConversation(row)
	}
	conversations := make([]*biz.Conversation, 0, len(pins))
	for _, pin := range pins {
		if conversation := byID[pin.ConversationID]; conversation != nil {
			conversations = append(conversations, conversation)
		}
	}
	return conversations, nil
}

func validateConversationPin(pin *biz.ConversationPin) error {
	if pin == nil || pin.ID == uuid.Nil || pin.ConversationID == uuid.Nil || pin.FromEndUserID == "" || pin.FromSubjectType == "" {
		return biz.ErrInvalidArgument
	}
	return (biz.DeploymentRef{TenantID: pin.TenantID, AppID: pin.AppID, EnvironmentID: pin.EnvironmentID}).Validate()
}

func pinPredicates(pin *biz.ConversationPin) []predicate.PinnedConversation {
	return []predicate.PinnedConversation{
		entpin.TenantID(pin.TenantID),
		entpin.AppID(pin.AppID),
		entpin.EnvironmentID(pin.EnvironmentID),
		entpin.ConversationID(pin.ConversationID),
		entpin.FromEndUserID(pin.FromEndUserID),
		entpin.FromSubjectType(pin.FromSubjectType),
	}
}

func activePinnedConversation(q biz.ConversationPinListQuery) predicate.PinnedConversation {
	return func(pins *entsql.Selector) {
		conversations := entsql.Table(entconversation.Table)
		pins.Where(entsql.Exists(
			entsql.Select(conversations.C(entconversation.FieldID)).
				From(conversations).
				Where(entsql.And(
					entsql.ColumnsEQ(conversations.C(entconversation.FieldID), pins.C(entpin.FieldConversationID)),
					entsql.EQ(conversations.C(entconversation.FieldTenantID), q.Ref.TenantID),
					entsql.EQ(conversations.C(entconversation.FieldAppID), q.Ref.AppID),
					entsql.EQ(conversations.C(entconversation.FieldEnvironmentID), q.Ref.EnvironmentID),
					entsql.EQ(conversations.C(entconversation.FieldFromEndUserID), q.FromEndUserID),
					entsql.EQ(conversations.C(entconversation.FieldFromSubjectType), q.FromSubjectType),
					entsql.EQ(conversations.C(entconversation.FieldIsDeleted), false),
				)),
		))
	}
}
