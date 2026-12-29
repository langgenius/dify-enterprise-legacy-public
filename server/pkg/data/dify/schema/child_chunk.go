package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// ChildChunk holds the schema definition for the child_chunks table.
// Extracted from /Users/gareth/Documents/Code/dify/api/models/dataset.py:912
type ChildChunk struct {
	ent.Schema
}

func (ChildChunk) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("created_by", uuid.UUID{}),
		field.UUID("updated_by", uuid.UUID{}).Optional().Nillable(),
	}
}

func (ChildChunk) Edges() []ent.Edge {
	return nil
}

func (ChildChunk) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "child_chunks",
			Skip:  true,
		},
	}
}
