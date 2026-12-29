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

// PluginInstallations holds the schema definition for the PluginInstallations entity.
type PluginInstallations struct {
	ent.Schema
}

// Fields of the PluginInstallations.
func (PluginInstallations) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.Time("created_at").Default(schemautil.CurrentUTC).Optional(),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC).Optional(),
		field.UUID("tenant_id", uuid.UUID{}).Optional(),
		field.String("plugin_id").MaxLen(255).Optional(),
		field.String("plugin_unique_identifier").MaxLen(255).Optional(),
		field.String("runtime_type").MaxLen(127).Optional(),
		field.Int64("endpoints_setups").Optional(),
		field.Int64("endpoints_active").Optional(),
		field.String("source").MaxLen(63).Optional(),
		field.Text("meta").Optional(),
	}
}

// Edges of the PluginInstallations.
func (PluginInstallations) Edges() []ent.Edge {
	return []ent.Edge{}
}

// Indexes of the PluginInstallations.
func (PluginInstallations) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("plugin_unique_identifier"),
		index.Fields("plugin_id"),
		index.Fields("tenant_id"),
	}
}

func (PluginInstallations) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "plugin_installations"},
	}
}
