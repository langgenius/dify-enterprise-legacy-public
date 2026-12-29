package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

type Pipeline struct {
	ent.Schema
}

func (Pipeline) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.UUID("tenant_id", uuid.UUID{}),
		field.String("name"),
		field.UUID("workflow_id", uuid.UUID{}),
		field.Bool("is_published").Default(false),
		field.Bool("is_public").Default(false),
		field.UUID("created_by", uuid.UUID{}).Optional(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.UUID("updated_by", uuid.UUID{}).Optional(),
		field.Time("updated_at").Default(schemautil.CurrentUTC),
	}
}

func (Pipeline) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "pipelines"},
	}
}

func (Pipeline) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("datasets", Dataset.Type).Unique(),
	}
}
