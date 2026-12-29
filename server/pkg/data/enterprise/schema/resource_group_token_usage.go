package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// ResourceGroupTokenUsage holds the schema definition for the ResourceGroupTokenUsage entity.
type ResourceGroupTokenUsage struct {
	ent.Schema
}

// Fields of the ResourceGroupTokenUsage.
func (ResourceGroupTokenUsage) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Default(uuid.New),
		field.UUID("resource_group_id", uuid.UUID{}),
		field.UUID("app_id", uuid.UUID{}),
		field.Int64("token_count").Default(0),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

// Edges of the ResourceGroupTokenUsage.
func (ResourceGroupTokenUsage) Edges() []ent.Edge {
	return nil
}

// Indexes of the ResourceGroupTokenUsage.
func (ResourceGroupTokenUsage) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("resource_group_id", "app_id").Unique(),
	}
}

func (ResourceGroupTokenUsage) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "resource_group_token_usage",
		},
	}
}
