package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// ToolModelInvoke holds the schema definition for the ToolModelInvoke entity.
// Source: /Users/gareth/Documents/Code/dify/api/models/tools.py:369
// Table: tool_model_invokes
type ToolModelInvoke struct {
	ent.Schema
}

func (ToolModelInvoke) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("user_id", uuid.UUID{}),
		field.UUID("tenant_id", uuid.UUID{}),
	}
}

func (ToolModelInvoke) Edges() []ent.Edge {
	return nil
}

func (ToolModelInvoke) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "tool_model_invokes",
			Skip:  true,
		},
	}
}
