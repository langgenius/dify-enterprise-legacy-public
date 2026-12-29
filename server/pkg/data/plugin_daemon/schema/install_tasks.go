package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"

	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

type InstallTasks struct {
	ent.Schema
}

func (InstallTasks) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Unique(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC),
		field.String("status").Default("pending"),
		field.String("plugins").Default("[]"),
		field.String("tenant_id").Default(""),
	}
}

func (InstallTasks) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "install_tasks",
			Skip:  true,
		},
	}
}
