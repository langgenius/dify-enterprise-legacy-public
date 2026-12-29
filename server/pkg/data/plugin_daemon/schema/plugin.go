package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// Plugin is the model entity for the Plugin schema.
type Plugin struct {
	ent.Schema
}

// Fields of the Plugin.
func (Plugin) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Unique(),
		field.String("plugin_unique_identifier").Unique(),
		field.String("plugin_id").Unique(),
		field.String("source"),
	}
}

func (Plugin) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table: "plugins",
			Skip:  true,
		},
	}
}
