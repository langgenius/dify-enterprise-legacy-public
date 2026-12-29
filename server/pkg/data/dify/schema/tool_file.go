package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// ToolFile holds the schema definition for the ToolFile entity.
// Source: /Users/gareth/Documents/Code/dify/api/models/tools.py:460
// Table: tool_files
// Note: Stores file metadata generated in workflows, not only files created by agent
type ToolFile struct {
	ent.Schema
}

func (ToolFile) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("user_id", uuid.UUID{}),
		field.UUID("tenant_id", uuid.UUID{}),
	}
}

func (ToolFile) Edges() []ent.Edge {
	return nil
}

func (ToolFile) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "tool_files",
			Skip:  true,
		},
	}
}
