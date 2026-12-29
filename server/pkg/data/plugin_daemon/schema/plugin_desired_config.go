package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// PluginDesiredConfig holds the runtime configuration for a plugin instance.
type PluginDesiredConfig struct {
	ent.Schema
}

func (PluginDesiredConfig) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			StorageKey("instance_name").
			MaxLen(255).
			Unique().
			Immutable(),
		field.String("plugin_uid").
			MaxLen(255).
			NotEmpty(),
		field.Text("env_json").
			Default("{}"),
		field.Text("resource_json").
			Default("{}"),
		field.Int("replica").
			Default(1),
		field.Int64("config_version").
			Default(1),
		field.Time("deleted_at").
			Optional().
			Nillable(),
		field.Time("updated_at").
			Default(schemautil.CurrentUTC).
			UpdateDefault(schemautil.CurrentUTC),
	}
}

func (PluginDesiredConfig) Edges() []ent.Edge {
	return nil
}

func (PluginDesiredConfig) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("updated_at", "id"),
		index.Fields("plugin_uid"),
	}
}

func (PluginDesiredConfig) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "plugin_desired_configs"},
	}
}
