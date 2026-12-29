package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// PluginDesiredState holds the desired lifecycle state for a plugin instance.
type PluginDesiredState struct {
	ent.Schema
}

func (PluginDesiredState) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			StorageKey("instance_name").
			MaxLen(255).
			Unique().
			Immutable(),
		field.String("plugin_uid").
			MaxLen(255).
			NotEmpty(),
		field.String("plugin_id").
			MaxLen(255).
			NotEmpty(),
		field.String("display_name").
			MaxLen(255).
			Default(""),
		field.String("builder").
			MaxLen(255).
			Default(""),
		field.String("image_ref").
			MaxLen(512).
			Optional().
			Nillable(),
		field.String("restart_nonce").
			MaxLen(64).
			Default(""),
		field.Int64("generation").
			Default(1),
		field.Time("deleted_at").
			Optional().
			Nillable(),
		field.Time("created_at").
			Default(schemautil.CurrentUTC).
			Immutable(),
		field.Time("updated_at").
			Default(schemautil.CurrentUTC).
			UpdateDefault(schemautil.CurrentUTC),
	}
}

func (PluginDesiredState) Edges() []ent.Edge {
	return nil
}

func (PluginDesiredState) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("updated_at", "id"),
		index.Fields("plugin_uid"),
		index.Fields("deleted_at", "id"),
	}
}

func (PluginDesiredState) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "plugin_desired_states"},
	}
}
