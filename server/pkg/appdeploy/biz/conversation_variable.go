package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data"
)

var ErrConversationVariableNotFound = errors.New("conversation variable not found")

type ConversationVariableTypeMismatchError struct {
	Name     string
	Expected string
	Actual   string
}

func (e *ConversationVariableTypeMismatchError) Error() string {
	return fmt.Sprintf("conversation variable %q expects %s, got %s", e.Name, e.Expected, e.Actual)
}

type ConversationVariable struct {
	ID             uuid.UUID
	ConversationID uuid.UUID
	TenantID       uuid.UUID
	AppID          uuid.UUID
	EnvironmentID  uuid.UUID
	Name           string
	ValueType      string
	Data           string
	Description    *string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type ConversationVariableListQuery struct {
	Ref            DeploymentRef
	ConversationID uuid.UUID
	After          *uuid.UUID
	Name           string
	Limit          int
}

type ConversationVariableRepo interface {
	data.AttachableTransactionalRepository[ConversationVariableTxRepo]
	ListByConversation(ctx context.Context, ref DeploymentRef, conversationID uuid.UUID) ([]*ConversationVariable, error)
	List(ctx context.Context, query ConversationVariableListQuery) ([]*ConversationVariable, error)
	Get(ctx context.Context, ref DeploymentRef, conversationID, id uuid.UUID) (*ConversationVariable, error)
	UpdateValue(ctx context.Context, ref DeploymentRef, conversationID, id uuid.UUID, data string, updatedAt time.Time) (*ConversationVariable, error)
}

type ConversationVariableTxRepo interface {
	Upsert(ctx context.Context, variables []*ConversationVariable) error
}

type ConversationVariableAccess struct {
	Ref             DeploymentRef
	FromEndUserID   string
	FromSubjectType RunPrincipalType
}

type ConversationVariableQuery struct {
	LastID *uuid.UUID
	Limit  int
	Name   string
}

type ConversationVariablePage struct {
	Variables []*ConversationVariable
	Limit     int
	HasMore   bool
}

type ConversationVariableUsecase struct {
	conversations ConversationRepo
	variables     ConversationVariableRepo
}

func NewConversationVariableUsecase(
	conversations ConversationRepo,
	variables ConversationVariableRepo,
) *ConversationVariableUsecase {
	return &ConversationVariableUsecase{conversations: conversations, variables: variables}
}

func (uc *ConversationVariableUsecase) List(
	ctx context.Context,
	access ConversationVariableAccess,
	conversationID uuid.UUID,
	query ConversationVariableQuery,
) (*ConversationVariablePage, error) {
	conversation, err := uc.ownedConversation(ctx, access, conversationID)
	if err != nil {
		return nil, err
	}
	limit := chatPageSize(query.Limit)
	rows, err := uc.variables.List(ctx, ConversationVariableListQuery{
		Ref:            access.Ref,
		ConversationID: conversation.ID,
		After:          query.LastID,
		Name:           query.Name,
		Limit:          limit + 1,
	})
	if err != nil {
		return nil, err
	}
	variables, hasMore := truncatePage(rows, limit)
	return &ConversationVariablePage{Variables: variables, Limit: limit, HasMore: hasMore}, nil
}

func (uc *ConversationVariableUsecase) Update(
	ctx context.Context,
	access ConversationVariableAccess,
	conversationID, variableID uuid.UUID,
	value any,
) (*ConversationVariable, error) {
	conversation, err := uc.ownedConversation(ctx, access, conversationID)
	if err != nil {
		return nil, err
	}
	variable, err := uc.variables.Get(ctx, access.Ref, conversation.ID, variableID)
	if err != nil {
		return nil, err
	}
	if !validConversationVariableValue(variable.ValueType, value) {
		return nil, &ConversationVariableTypeMismatchError{
			Name:     variable.Name,
			Expected: exposedConversationVariableType(variable.ValueType),
			Actual:   inferConversationVariableType(value),
		}
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil, ErrInvalidArgument
	}
	return uc.variables.UpdateValue(ctx, access.Ref, conversation.ID, variable.ID, string(data), timeNow())
}

func (uc *ConversationVariableUsecase) ownedConversation(
	ctx context.Context,
	access ConversationVariableAccess,
	id uuid.UUID,
) (*Conversation, error) {
	if err := access.Ref.Validate(); err != nil {
		return nil, err
	}
	if access.FromEndUserID == "" || !validConversationVariableSubjectType(access.FromSubjectType) {
		return nil, ErrInvalidArgument
	}
	conversation, err := uc.conversations.Get(ctx, access.Ref, id)
	if err != nil {
		return nil, err
	}
	if conversation.IsDeleted ||
		conversation.FromEndUserID != access.FromEndUserID ||
		conversation.FromSubjectType != string(access.FromSubjectType) {
		return nil, ErrConversationNotFound
	}
	return conversation, nil
}

func validConversationVariableSubjectType(subjectType RunPrincipalType) bool {
	switch subjectType {
	case RunPrincipalWebAppEndUser, RunPrincipalServiceAPIUser:
		return true
	default:
		return false
	}
}

func validConversationVariableValue(valueType string, value any) bool {
	switch valueType {
	case "number", "integer", "float":
		return isConversationNumber(value)
	case "string", "secret":
		_, ok := value.(string)
		return ok
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "file":
		_, ok := value.(map[string]any)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "array[any]":
		_, ok := value.([]any)
		return ok
	case "array[string]":
		return validConversationArray(value, func(item any) bool { _, ok := item.(string); return ok })
	case "array[number]":
		return validConversationArray(value, isConversationNumber)
	case "array[object]":
		return validConversationArray(value, func(item any) bool { _, ok := item.(map[string]any); return ok })
	case "array[file]":
		return validConversationArray(value, func(item any) bool { _, ok := item.(map[string]any); return ok })
	case "array[boolean]":
		return validConversationArray(value, func(item any) bool { _, ok := item.(bool); return ok })
	case "none":
		return value == nil
	default:
		return false
	}
}

func validConversationArray(value any, valid func(any) bool) bool {
	items, ok := value.([]any)
	if !ok {
		return false
	}
	for _, item := range items {
		if !valid(item) {
			return false
		}
	}
	return true
}

func isConversationNumber(value any) bool {
	switch value.(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64, json.Number:
		return true
	default:
		return false
	}
}

func exposedConversationVariableType(valueType string) string {
	switch valueType {
	case "integer", "float":
		return "number"
	default:
		return valueType
	}
}

func inferConversationVariableType(value any) string {
	if value == nil {
		return "none"
	}
	if isConversationNumber(value) {
		return "number"
	}
	switch value.(type) {
	case string:
		return "string"
	case bool:
		return "boolean"
	case map[string]any:
		return "object"
	case []any:
		return "array[any]"
	default:
		return "unknown"
	}
}
