package data

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entconversationvariable "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/conversationvariable"
)

var _ biz.ConversationVariableRepo = (*conversationVariableRepo)(nil)
var _ basedata.AttachableTransactionalRepository[biz.ConversationVariableTxRepo] = (*conversationVariableRepo)(nil)

type conversationVariableRepo struct {
	client      *enterprise_ent.Client
	transaction basedata.Transaction
}

func NewConversationVariableRepo(enterpriseClient basedata.EnterpriseClient) *conversationVariableRepo {
	return &conversationVariableRepo{client: (*enterprise_ent.Client)(enterpriseClient)}
}

func (r *conversationVariableRepo) Begin(
	ctx context.Context,
) (basedata.TransactionalRepository[biz.ConversationVariableTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("start conversation variable transaction: %w", err)
	}
	return &conversationVariableRepo{client: tx.Client(), transaction: tx}, nil
}

func (r *conversationVariableRepo) GetTx() basedata.Transaction { return r.transaction }

func (r *conversationVariableRepo) Unwrap() biz.ConversationVariableTxRepo { return r }

func (r *conversationVariableRepo) AttachTx(
	tx basedata.Transaction,
) (basedata.AttachableTransactionalRepository[biz.ConversationVariableTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	return basedata.AttachEntTx(tx, func(entTx *enterprise_ent.Tx) biz.ConversationVariableTxRepo {
		return &conversationVariableRepo{client: entTx.Client(), transaction: entTx}
	})
}

func (r *conversationVariableRepo) ListByConversation(
	ctx context.Context,
	ref biz.DeploymentRef,
	conversationID uuid.UUID,
) ([]*biz.ConversationVariable, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.client.ConversationVariable.Query().
		Where(
			entconversationvariable.ConversationID(conversationID),
			entconversationvariable.TenantID(ref.TenantID),
			entconversationvariable.AppID(ref.AppID),
			entconversationvariable.EnvironmentID(ref.EnvironmentID),
		).
		Order(enterprise_ent.Asc(entconversationvariable.FieldName)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("load conversation variables: %w", err)
	}
	return toConversationVariables(rows), nil
}

func (r *conversationVariableRepo) List(
	ctx context.Context,
	q biz.ConversationVariableListQuery,
) ([]*biz.ConversationVariable, error) {
	if err := validateConversationVariableListQuery(q); err != nil {
		return nil, err
	}
	query := r.scopedQuery(q.Ref, q.ConversationID)
	if q.Name != "" {
		query = query.Where(entconversationvariable.NameContainsFold(q.Name))
	}
	if q.After != nil {
		boundary, err := query.Clone().Where(entconversationvariable.ID(*q.After)).Only(ctx)
		if err != nil {
			if basedata.IsNotFound(err) {
				return nil, biz.ErrConversationVariableNotFound
			}
			return nil, fmt.Errorf("get conversation variable page boundary: %w", err)
		}
		query = query.Where(entconversationvariable.Or(
			entconversationvariable.CreatedAtGT(boundary.CreatedAt),
			entconversationvariable.And(
				entconversationvariable.CreatedAtEQ(boundary.CreatedAt),
				entconversationvariable.IDGT(boundary.ID),
			),
		))
	}
	rows, err := query.
		Order(
			enterprise_ent.Asc(entconversationvariable.FieldCreatedAt),
			enterprise_ent.Asc(entconversationvariable.FieldID),
		).
		Limit(q.Limit).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list conversation variables: %w", err)
	}
	return toConversationVariables(rows), nil
}

func (r *conversationVariableRepo) Get(
	ctx context.Context,
	ref biz.DeploymentRef,
	conversationID, id uuid.UUID,
) (*biz.ConversationVariable, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	row, err := r.scopedQuery(ref, conversationID).
		Where(entconversationvariable.ID(id)).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrConversationVariableNotFound
		}
		return nil, fmt.Errorf("get conversation variable: %w", err)
	}
	return toConversationVariable(row), nil
}

func (r *conversationVariableRepo) UpdateValue(
	ctx context.Context,
	ref biz.DeploymentRef,
	conversationID, id uuid.UUID,
	data string,
	updatedAt time.Time,
) (*biz.ConversationVariable, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	row, err := r.client.ConversationVariable.UpdateOneID(id).
		Where(
			entconversationvariable.ConversationID(conversationID),
			entconversationvariable.TenantID(ref.TenantID),
			entconversationvariable.AppID(ref.AppID),
			entconversationvariable.EnvironmentID(ref.EnvironmentID),
		).
		SetData(data).
		SetUpdatedAt(updatedAt).
		Save(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrConversationVariableNotFound
		}
		return nil, fmt.Errorf("update conversation variable value: %w", err)
	}
	return toConversationVariable(row), nil
}

func (r *conversationVariableRepo) Upsert(ctx context.Context, variables []*biz.ConversationVariable) error {
	if len(variables) == 0 {
		return nil
	}
	builders := make([]*enterprise_ent.ConversationVariableCreate, len(variables))
	for i, v := range variables {
		if err := validateConversationVariable(v); err != nil {
			return err
		}
		id := v.ID
		if id == uuid.Nil {
			id = uuid.New()
		}
		builders[i] = r.client.ConversationVariable.Create().
			SetID(id).
			SetConversationID(v.ConversationID).
			SetTenantID(v.TenantID).
			SetAppID(v.AppID).
			SetEnvironmentID(v.EnvironmentID).
			SetName(v.Name).
			SetValueType(v.ValueType).
			SetData(v.Data).
			SetNillableDescription(v.Description).
			SetCreatedAt(v.CreatedAt).
			SetUpdatedAt(v.UpdatedAt)
	}
	err := r.client.ConversationVariable.CreateBulk(builders...).
		OnConflictColumns(
			entconversationvariable.FieldConversationID,
			entconversationvariable.FieldName,
		).
		UpdateValueType().
		UpdateData().
		UpdateUpdatedAt().
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("upsert conversation variables: %w", err)
	}
	return nil
}

func (r *conversationVariableRepo) scopedQuery(
	ref biz.DeploymentRef,
	conversationID uuid.UUID,
) *enterprise_ent.ConversationVariableQuery {
	return r.client.ConversationVariable.Query().Where(
		entconversationvariable.ConversationID(conversationID),
		entconversationvariable.TenantID(ref.TenantID),
		entconversationvariable.AppID(ref.AppID),
		entconversationvariable.EnvironmentID(ref.EnvironmentID),
	)
}

func validateConversationVariableListQuery(q biz.ConversationVariableListQuery) error {
	if err := q.Ref.Validate(); err != nil {
		return err
	}
	if q.ConversationID == uuid.Nil || q.Limit <= 0 {
		return biz.ErrInvalidArgument
	}
	return nil
}

func validateConversationVariable(v *biz.ConversationVariable) error {
	if v == nil || v.ConversationID == uuid.Nil || v.Name == "" {
		return biz.ErrInvalidArgument
	}
	return (biz.DeploymentRef{TenantID: v.TenantID, AppID: v.AppID, EnvironmentID: v.EnvironmentID}).Validate()
}

func toConversationVariable(row *enterprise_ent.ConversationVariable) *biz.ConversationVariable {
	return &biz.ConversationVariable{
		ID:             row.ID,
		ConversationID: row.ConversationID,
		TenantID:       row.TenantID,
		AppID:          row.AppID,
		EnvironmentID:  row.EnvironmentID,
		Name:           row.Name,
		ValueType:      row.ValueType,
		Data:           row.Data,
		Description:    row.Description,
		CreatedAt:      row.CreatedAt.UTC(),
		UpdatedAt:      row.UpdatedAt.UTC(),
	}
}

func toConversationVariables(rows []*enterprise_ent.ConversationVariable) []*biz.ConversationVariable {
	out := make([]*biz.ConversationVariable, len(rows))
	for i, row := range rows {
		out[i] = toConversationVariable(row)
	}
	return out
}
