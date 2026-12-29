package service

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/structpb"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func (s *ServiceAPIService) ListServiceAPIConversationVariables(
	ctx context.Context,
	req *v1.ListServiceAPIConversationVariablesRequest,
) (*structpb.Struct, error) {
	ref, err := s.authenticateChat(ctx)
	if err != nil {
		return nil, err
	}
	conversationID, err := uuid.Parse(req.GetConversationId())
	if err != nil {
		return nil, mapError(biz.ErrInvalidArgument)
	}
	lastID, err := optionalUUID(req.GetLastId())
	if err != nil {
		return nil, mapError(err)
	}
	page, err := s.variables.List(ctx, serviceAPIVariableAccess(ref, req.GetUser()), conversationID, biz.ConversationVariableQuery{
		LastID: lastID,
		Limit:  int(req.GetLimit()),
		Name:   req.GetVariableName(),
	})
	if err != nil {
		return nil, mapServiceAPIVariableError(err)
	}
	data := make([]any, len(page.Variables))
	for i, variable := range page.Variables {
		payload, err := serviceAPIConversationVariablePayload(variable)
		if err != nil {
			return nil, mapError(err)
		}
		data[i] = payload
	}
	return webAppChatPage(page.Limit, page.HasMore, data)
}

func (s *ServiceAPIService) UpdateServiceAPIConversationVariable(
	ctx context.Context,
	req *v1.UpdateServiceAPIConversationVariableRequest,
) (*structpb.Struct, error) {
	ref, err := s.authenticateChat(ctx)
	if err != nil {
		return nil, err
	}
	conversationID, err := uuid.Parse(req.GetConversationId())
	if err != nil {
		return nil, mapError(biz.ErrInvalidArgument)
	}
	variableID, err := uuid.Parse(req.GetVariableId())
	if err != nil || req.GetValue() == nil {
		return nil, mapError(biz.ErrInvalidArgument)
	}
	variable, err := s.variables.Update(
		ctx,
		serviceAPIVariableAccess(ref, req.GetUser()),
		conversationID,
		variableID,
		req.GetValue().AsInterface(),
	)
	if err != nil {
		return nil, mapServiceAPIVariableError(err)
	}
	payload, err := serviceAPIConversationVariablePayload(variable)
	if err != nil {
		return nil, mapError(err)
	}
	response, err := structpb.NewStruct(payload)
	if err != nil {
		return nil, mapError(fmt.Errorf("build service api conversation variable response: %w", err))
	}
	return response, nil
}

func serviceAPIVariableAccess(ref biz.DeploymentRef, user string) biz.ConversationVariableAccess {
	return biz.ConversationVariableAccess{
		Ref:             ref,
		FromEndUserID:   user,
		FromSubjectType: biz.RunPrincipalServiceAPIUser,
	}
}

func mapServiceAPIVariableError(err error) error {
	var mismatch *biz.ConversationVariableTypeMismatchError
	switch {
	case stderrors.Is(err, biz.ErrConversationNotFound):
		return kratoserrors.NotFound("not_found", "Conversation Not Exists.")
	case stderrors.Is(err, biz.ErrConversationVariableNotFound):
		return kratoserrors.NotFound("not_found", "Conversation Variable Not Exists.")
	case stderrors.As(err, &mismatch):
		return kratoserrors.BadRequest(
			"bad_request",
			fmt.Sprintf(
				"Type mismatch: variable '%s' expects %s, but got %s type",
				mismatch.Name,
				mismatch.Expected,
				mismatch.Actual,
			),
		)
	default:
		return mapError(err)
	}
}

func serviceAPIConversationVariablePayload(variable *biz.ConversationVariable) (map[string]any, error) {
	value, err := serviceAPIConversationVariableValue(variable.Data)
	if err != nil {
		return nil, fmt.Errorf("decode conversation variable %s: %w", variable.ID, err)
	}
	var description any
	if variable.Description != nil {
		description = *variable.Description
	}
	return map[string]any{
		"id":          variable.ID.String(),
		"name":        variable.Name,
		"value_type":  serviceAPIConversationVariableType(variable.ValueType),
		"value":       value,
		"description": description,
		"created_at":  float64(variable.CreatedAt.Unix()),
		"updated_at":  float64(variable.UpdatedAt.Unix()),
	}, nil
}

func serviceAPIConversationVariableValue(data string) (any, error) {
	var value any
	if err := json.Unmarshal([]byte(data), &value); err != nil {
		return nil, err
	}
	switch value := value.(type) {
	case nil:
		return nil, nil
	case string:
		return value, nil
	default:
		canonical, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		return string(canonical), nil
	}
}

func serviceAPIConversationVariableType(valueType string) string {
	switch valueType {
	case "integer", "float":
		return "number"
	default:
		return valueType
	}
}
