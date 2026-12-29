package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type ToolApiProvider struct {
	ent.Schema
}

func (ToolApiProvider) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("user_id", uuid.UUID{}),
		field.UUID("tenant_id", uuid.UUID{}),
	}
}

func (ToolApiProvider) Edges() []ent.Edge {
	return nil
}

func (ToolApiProvider) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "tool_api_providers",
			Skip:  true,
		},
	}
}
