package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

type ServerlessRuntime struct {
	ent.Schema
}

func (ServerlessRuntime) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table: "serverless_runtimes",
		},
	}
}

func (ServerlessRuntime) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Unique(),
		field.String("plugin_unique_identifier"),
		field.String("function_url"),
		field.String("function_name"),
		field.String("type"),
	}
}
