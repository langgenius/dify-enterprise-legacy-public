package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

type DifyEndUser struct {
	ent.Schema
}

func (DifyEndUser) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.String("tenant_id").NotEmpty(),
		field.String("name").Nillable(),
		field.String("app_id").NotEmpty(),
		field.String("type").NotEmpty(),
		field.String("external_user_id").Optional(),
		field.Bool("is_anonymous"),
		field.String("session_id").NotEmpty(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC),
	}
}

func (DifyEndUser) Edges() []ent.Edge {
	return nil
}

func (DifyEndUser) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "end_users",
			Skip:  true,
		},
	}
}
