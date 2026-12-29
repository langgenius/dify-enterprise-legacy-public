package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// DatasetPermission holds the schema definition for the dataset_permissions table.
// Extracted from https://github.com/langgenius/dify/blob/main/api/models/dataset.py
type DatasetPermission struct {
	ent.Schema
}

func (DatasetPermission) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("account_id", uuid.UUID{}),
	}
}

func (DatasetPermission) Edges() []ent.Edge {
	return nil
}

func (DatasetPermission) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "dataset_permissions",
			Skip:  true,
		},
	}
}
