package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// DocumentPipelineExecutionLog holds the schema definition for the document_pipeline_execution_logs table.
// Extracted from /Users/gareth/Documents/Code/dify/api/models/dataset.py:1504
type DocumentPipelineExecutionLog struct {
	ent.Schema
}

func (DocumentPipelineExecutionLog) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("document_id", uuid.UUID{}),
		field.UUID("created_by", uuid.UUID{}).Optional().Nillable(),
	}
}

func (DocumentPipelineExecutionLog) Edges() []ent.Edge {
	return nil
}

func (DocumentPipelineExecutionLog) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "document_pipeline_execution_logs",
			Skip:  true,
		},
	}
}
