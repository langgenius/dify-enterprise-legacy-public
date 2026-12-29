package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// PipelineCustomizedTemplate holds the schema definition for the pipeline_customized_templates table.
// Extracted from /Users/gareth/Documents/Code/dify/api/models/dataset.py:1432
type PipelineCustomizedTemplate struct {
	ent.Schema
}

func (PipelineCustomizedTemplate) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("created_by", uuid.UUID{}),
		field.UUID("updated_by", uuid.UUID{}).Optional().Nillable(),
	}
}

func (PipelineCustomizedTemplate) Edges() []ent.Edge {
	return nil
}

func (PipelineCustomizedTemplate) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "pipeline_customized_templates",
			Skip:  true,
		},
	}
}
