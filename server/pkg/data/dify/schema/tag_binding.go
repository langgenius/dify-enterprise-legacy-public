package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type TagBinding struct {
	ent.Schema
}

func (TagBinding) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("created_by", uuid.UUID{}),
	}
}

func (TagBinding) Edges() []ent.Edge {
	return nil
}

func (TagBinding) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "tag_bindings",
			Skip:  true,
		},
	}
}
