package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// ExternalKnowledgeBinding holds the schema definition for the external_knowledge_bindings table.
// Extracted from /Users/gareth/Documents/Code/dify/api/models/dataset.py:1280
type ExternalKnowledgeBinding struct {
	ent.Schema
}

func (ExternalKnowledgeBinding) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("created_by", uuid.UUID{}),
	}
}

func (ExternalKnowledgeBinding) Edges() []ent.Edge {
	return nil
}

func (ExternalKnowledgeBinding) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "external_knowledge_bindings",
			Skip:  true,
		},
	}
}
