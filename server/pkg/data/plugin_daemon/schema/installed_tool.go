package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// ToolInstallation holds the schema definition for the ToolInstallation entity.
// This corresponds to the tool_installations table for tool plugins.
type ToolInstallation struct {
	ent.Schema
}

// Fields of the ToolInstallation.
func (ToolInstallation) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New).
			Unique(),
		field.Time("created_at").
			Default(schemautil.CurrentUTC).
			Optional(),
		field.Time("updated_at").
			Default(schemautil.CurrentUTC).
			UpdateDefault(schemautil.CurrentUTC).
			Optional(),
		field.UUID("tenant_id", uuid.UUID{}).
			Optional(),
		field.String("provider").
			MaxLen(127).
			Optional(),
		field.String("plugin_unique_identifier").
			MaxLen(255).
			Optional(),
		field.String("plugin_id").
			MaxLen(255).
			Optional(),
	}
}

// Edges of the ToolInstallation.
func (ToolInstallation) Edges() []ent.Edge {
	return nil
}

// Indexes of the ToolInstallation.
func (ToolInstallation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("plugin_unique_identifier"),
		index.Fields("provider"),
		index.Fields("tenant_id"),
		index.Fields("plugin_id"),
	}
}

func (ToolInstallation) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "tool_installations"},
	}
}
