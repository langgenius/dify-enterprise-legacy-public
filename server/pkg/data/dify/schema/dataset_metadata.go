package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// DatasetMetadata holds the schema definition for the dataset_metadatas table.
// Extracted from /Users/gareth/Documents/Code/dify/api/models/dataset.py:1351
type DatasetMetadata struct {
	ent.Schema
}

func (DatasetMetadata) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("created_by", uuid.UUID{}),
		field.UUID("updated_by", uuid.UUID{}).Optional().Nillable(),
	}
}

func (DatasetMetadata) Edges() []ent.Edge {
	return nil
}

func (DatasetMetadata) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "dataset_metadatas",
			Skip:  true,
		},
	}
}
