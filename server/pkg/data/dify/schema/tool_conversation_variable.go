package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// ToolConversationVariables holds the schema definition for the ToolConversationVariables entity.
// Source: /Users/gareth/Documents/Code/dify/api/models/tools.py:419
// Table: tool_conversation_variables
// Note: Marked as @deprecated in Python
type ToolConversationVariables struct {
	ent.Schema
}

func (ToolConversationVariables) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("user_id", uuid.UUID{}),
		field.UUID("tenant_id", uuid.UUID{}),
	}
}

func (ToolConversationVariables) Edges() []ent.Edge {
	return nil
}

func (ToolConversationVariables) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "tool_conversation_variables",
			Skip:  true,
		},
	}
}
