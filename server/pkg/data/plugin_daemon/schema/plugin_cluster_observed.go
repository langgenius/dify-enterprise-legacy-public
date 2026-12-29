package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// PluginClusterObserved tracks per-cluster per-instance sync progress.
type PluginClusterObserved struct {
	ent.Schema
}

func (PluginClusterObserved) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.String("cluster_id").
			MaxLen(128).
			NotEmpty(),
		field.String("instance_name").
			MaxLen(255).
			NotEmpty(),
		field.Int64("observed_generation").
			Default(0),
		field.Int64("observed_config_ver").
			Default(0),
		field.Int64("last_attempted_generation").
			Default(0),
		field.String("last_status").
			MaxLen(32).
			Default("pending"),
		field.Text("last_error").
			Default(""),
		field.Int("attempt_count").
			Default(0),
		field.Time("last_applied_at").
			Optional().
			Nillable(),
		field.Time("updated_at").
			Default(schemautil.CurrentUTC).
			UpdateDefault(schemautil.CurrentUTC),
	}
}

func (PluginClusterObserved) Edges() []ent.Edge {
	return nil
}

func (PluginClusterObserved) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("cluster_id", "instance_name").Unique(),
		index.Fields("cluster_id", "last_status"),
		index.Fields("instance_name"),
	}
}

func (PluginClusterObserved) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "plugin_cluster_observed"},
	}
}
