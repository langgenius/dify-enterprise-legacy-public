package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// DatasetMetadataBinding holds the schema definition for the dataset_metadata_bindings table.
// Extracted from /Users/gareth/Documents/Code/dify/api/models/dataset.py:1380
type DatasetMetadataBinding struct {
	ent.Schema
}

func (DatasetMetadataBinding) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("created_by", uuid.UUID{}),
	}
}

func (DatasetMetadataBinding) Edges() []ent.Edge {
	return nil
}

func (DatasetMetadataBinding) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "dataset_metadata_bindings",
			Skip:  true,
		},
	}
}
