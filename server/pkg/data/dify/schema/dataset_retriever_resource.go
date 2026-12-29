package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// DatasetRetrieverResource holds the schema definition for the DatasetRetrieverResource entity.
// Source: /Users/gareth/Documents/Code/dify/api/models/model.py:1952
// Table: dataset_retriever_resources
type DatasetRetrieverResource struct {
	ent.Schema
}

func (DatasetRetrieverResource) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("message_id", uuid.UUID{}),
		field.UUID("created_by", uuid.UUID{}),
	}
}

func (DatasetRetrieverResource) Edges() []ent.Edge {
	return nil
}

func (DatasetRetrieverResource) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "dataset_retriever_resources",
			Skip:  true,
		},
	}
}
