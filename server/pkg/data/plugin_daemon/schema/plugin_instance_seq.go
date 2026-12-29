package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// PluginInstanceSeq tracks the last allocated sequence number per plugin_id.
type PluginInstanceSeq struct {
	ent.Schema
}

func (PluginInstanceSeq) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			StorageKey("plugin_id").
			MaxLen(255).
			Unique().
			Immutable(),
		field.Int64("last_seq").
			Default(0),
	}
}

func (PluginInstanceSeq) Edges() []ent.Edge {
	return nil
}

func (PluginInstanceSeq) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "plugin_instance_seq"},
	}
}
