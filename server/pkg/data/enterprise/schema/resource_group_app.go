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

// ResourceGroupApp holds the schema definition for the ResourceGroupApp entity.
type ResourceGroupApp struct {
	ent.Schema
}

// Fields of the ResourceGroupApp.
func (ResourceGroupApp) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Default(uuid.New),
		field.UUID("resource_group_id", uuid.UUID{}),
		field.UUID("app_id", uuid.UUID{}),
		field.String("app_name").Default(""),
		field.Int32("app_status").Default(0),
		field.String("workspace_id").Default(""),
		field.String("workspace_name").Default(""),
		field.Time("created_at").Default(schemautil.CurrentUTC),
	}
}

// Edges of the ResourceGroupApp.
func (ResourceGroupApp) Edges() []ent.Edge {
	return nil
}

// Indexes of the ResourceGroupApp.
func (ResourceGroupApp) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("resource_group_id"),
		index.Fields("app_id"),
		index.Fields("resource_group_id", "app_id").Unique(),
	}
}

func (ResourceGroupApp) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "resource_group_apps",
		},
	}
}
