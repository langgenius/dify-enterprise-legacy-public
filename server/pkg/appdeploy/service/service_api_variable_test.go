package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
)

func TestServiceAPIService_ConversationVariableLifecycleMatchesDifyContract(t *testing.T) {
	fixture := newServiceAPIChatFixture(t)
	description := "Customer profile"
	variable := fixture.seedVariable(t, &biz.ConversationVariable{
		ID:          uuid.New(),
		Name:        "profile",
		ValueType:   "object",
		Data:        `{"b":2,"a":1}`,
		Description: &description,
	})
	fixture.seedVariable(t, &biz.ConversationVariable{
		ID:        uuid.New(),
		Name:      "visits",
		ValueType: "integer",
		Data:      "1",
	})
	limit := int32(20)
	name := variable.Name

	listed, err := fixture.service.ListServiceAPIConversationVariables(
		fixture.ctx,
		&v1.ListServiceAPIConversationVariablesRequest{
			User: fixture.user, ConversationId: fixture.conversation.ID.String(), Limit: &limit, VariableName: &name,
		},
	)
	require.NoError(t, err)
	require.Equal(t, map[string]any{
		"limit":    float64(20),
		"has_more": false,
		"data": []any{map[string]any{
			"id":          variable.ID.String(),
			"name":        "profile",
			"value_type":  "object",
			"value":       `{"a":1,"b":2}`,
			"description": description,
			"created_at":  float64(variable.CreatedAt.Unix()),
			"updated_at":  float64(variable.UpdatedAt.Unix()),
		}},
	}, listed.AsMap())

	value, err := structpb.NewValue(map[string]any{"z": 3, "a": 1})
	require.NoError(t, err)
	updated, err := fixture.service.UpdateServiceAPIConversationVariable(
		fixture.ctx,
		&v1.UpdateServiceAPIConversationVariableRequest{
			ConversationId: fixture.conversation.ID.String(), VariableId: variable.ID.String(), User: fixture.user, Value: value,
		},
	)
	require.NoError(t, err)
	require.Equal(t, `{"a":1,"z":3}`, updated.AsMap()["value"])
	require.Equal(t, description, updated.AsMap()["description"])
}

func TestServiceAPIConversationVariableValueUsesCanonicalJSON(t *testing.T) {
	tests := map[string]struct {
		data string
		want any
	}{
		"null":    {data: "null", want: nil},
		"string":  {data: `"plain"`, want: "plain"},
		"boolean": {data: "true", want: "true"},
		"array":   {data: `[true,"x",null]`, want: `[true,"x",null]`},
		"object":  {data: `{"b":false,"a":1}`, want: `{"a":1,"b":false}`},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			value, err := serviceAPIConversationVariableValue(test.data)
			require.NoError(t, err)
			require.Equal(t, test.want, value)
		})
	}
}

func TestServiceAPIService_ConversationVariablesHideAnotherUser(t *testing.T) {
	fixture := newServiceAPIChatFixture(t)
	variable := fixture.seedVariable(t, &biz.ConversationVariable{
		ID: uuid.New(), Name: "profile", ValueType: "string", Data: `"customer"`,
	})

	_, err := fixture.service.ListServiceAPIConversationVariables(
		fixture.ctx,
		&v1.ListServiceAPIConversationVariablesRequest{
			User: "customer-2", ConversationId: fixture.conversation.ID.String(),
		},
	)
	require.Equal(t, http.StatusNotFound, int(kratoserrors.Code(err)))
	require.Equal(t, "not_found", kratoserrors.Reason(err))

	_, err = fixture.service.UpdateServiceAPIConversationVariable(
		fixture.ctx,
		&v1.UpdateServiceAPIConversationVariableRequest{
			ConversationId: fixture.conversation.ID.String(), VariableId: variable.ID.String(),
			User: "customer-2", Value: structpb.NewStringValue("other"),
		},
	)
	require.Equal(t, http.StatusNotFound, int(kratoserrors.Code(err)))
	require.Equal(t, "not_found", kratoserrors.Reason(err))
}

func TestServiceAPIService_ConversationVariableRejectsTypeMismatch(t *testing.T) {
	fixture := newServiceAPIChatFixture(t)
	variable := fixture.seedVariable(t, &biz.ConversationVariable{
		ID: uuid.New(), Name: "visits", ValueType: "number", Data: "1",
	})

	_, err := fixture.service.UpdateServiceAPIConversationVariable(
		fixture.ctx,
		&v1.UpdateServiceAPIConversationVariableRequest{
			ConversationId: fixture.conversation.ID.String(), VariableId: variable.ID.String(),
			User: fixture.user, Value: structpb.NewBoolValue(true),
		},
	)
	require.Equal(t, http.StatusBadRequest, int(kratoserrors.Code(err)))
	require.Equal(t, "bad_request", kratoserrors.Reason(err))
	require.Equal(t, "Type mismatch: variable 'visits' expects number, but got boolean type", kratoserrors.FromError(err).Message)
}

func (f *serviceAPIChatFixture) seedVariable(t *testing.T, variable *biz.ConversationVariable) *biz.ConversationVariable {
	t.Helper()
	now := time.Now().UTC()
	variable.ConversationID = f.conversation.ID
	variable.TenantID = f.ref.TenantID
	variable.AppID = f.ref.AppID
	variable.EnvironmentID = f.ref.EnvironmentID
	variable.CreatedAt = now
	variable.UpdatedAt = now
	repo := appdeploydata.NewConversationVariableRepo(f.repos.enterprise)
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, tx biz.ConversationVariableTxRepo) error {
		return tx.Upsert(ctx, []*biz.ConversationVariable{variable})
	}))
	return variable
}
