package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// ExternalKnowledgeAPI holds the schema definition for the external_knowledge_apis table.
// Extracted from /Users/gareth/Documents/Code/dify/api/models/dataset.py:1219
type ExternalKnowledgeAPI struct {
	ent.Schema
}

func (ExternalKnowledgeAPI) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("created_by", uuid.UUID{}),
		field.UUID("updated_by", uuid.UUID{}).Optional().Nillable(),
	}
}

func (ExternalKnowledgeAPI) Edges() []ent.Edge {
	return nil
}

func (ExternalKnowledgeAPI) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "external_knowledge_apis",
			Skip:  true,
		},
	}
}
