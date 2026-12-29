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

// PluginDeclaration holds the schema definition for the PluginDeclaration entity.
// This corresponds to the plugin_declarations table.
type PluginDeclaration struct {
	ent.Schema
}

// Fields of the PluginDeclaration.
func (PluginDeclaration) Fields() []ent.Field {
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
		field.String("plugin_unique_identifier").
			MaxLen(255).
			Unique().
			Optional(),
		field.String("plugin_id").
			MaxLen(255).
			Optional(),
		field.Text("declaration").
			Optional(),
	}
}

// Edges of the PluginDeclaration.
func (PluginDeclaration) Edges() []ent.Edge {
	return nil
}

// Indexes of the PluginDeclaration.
func (PluginDeclaration) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("plugin_id"),
		index.Fields("plugin_unique_identifier"),
	}
}

func (PluginDeclaration) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "plugin_declarations"},
	}
}
