package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type PluginGlobalReference struct {
	ent.Schema
}

func (PluginGlobalReference) Fields() []ent.Field {
	return []ent.Field{
		field.String("plugin_unique_identifier").Unique(),
		field.String("global_tenant_id").Unique(),
	}
}

func (PluginGlobalReference) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table: "plugin_global_references",
		},
	}
}

func (PluginGlobalReference) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("plugin_unique_identifier", "global_tenant_id").Unique(),
	}
}
