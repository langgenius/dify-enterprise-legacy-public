package telemetry

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
)

func TestWorkflowRunEventCarriesConversationDimensionsOnlyForChatTurns(t *testing.T) {
	base := WorkflowRunEvent{
		RunID:           sampleRunID,
		TraceRunID:      sampleRunID,
		WorkflowVersion: "test-version",
		CreatedBy:       "user-1",
		CreatedByRole:   CreatedByRoleEndUser,
		InvokeFrom:      runtimeidentity.InvokeFromWebApp,
	}

	t.Run("chat turn", func(t *testing.T) {
		exp := installMemLogProvider(t)
		event := base
		event.ConversationID = "conversation-1"
		event.MessageID = "message-1"

		EmitWorkflowRunEvent(context.Background(), event)

		attrs := attrMap(t, exp.all()[0])
		require.Equal(t, "conversation-1", attrs[attrConversationID].AsString())
		require.Equal(t, "message-1", attrs[attrMessageID].AsString())
	})

	t.Run("workflow run", func(t *testing.T) {
		exp := installMemLogProvider(t)

		EmitWorkflowRunEvent(context.Background(), base)

		attrs := attrMap(t, exp.all()[0])
		require.NotContains(t, attrs, attrConversationID,
			"a workflow run belongs to no conversation, so the dimension stays absent")
		require.NotContains(t, attrs, attrMessageID)
	})
}
