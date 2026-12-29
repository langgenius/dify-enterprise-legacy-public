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

type PluginInstanceConfigs struct {
	ent.Schema
}

func (PluginInstanceConfigs) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.String("plugin_instance_id"),
		field.String("plugin_unique_identifier"),
		field.String("key").MaxLen(255).NotEmpty(),
		field.Text("value").Default(""),
		field.Text("saved_value").Default(""),
		field.Bool("is_dirty").Default(false),
		field.Enum("config_type").Values("resource", "env"),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

func (PluginInstanceConfigs) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("plugin_instance_id"),
	}
}

func (PluginInstanceConfigs) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table: "plugin_instance_configs",
		},
	}
}
