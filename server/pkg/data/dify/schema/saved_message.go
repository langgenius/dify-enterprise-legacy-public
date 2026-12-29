package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type SavedMessage struct {
	ent.Schema
}

func (SavedMessage) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("app_id", uuid.UUID{}),
		field.String("created_by_role").MaxLen(255).Default("end_user"),
		field.UUID("created_by", uuid.UUID{}),
	}
}

func (SavedMessage) Edges() []ent.Edge {
	return nil
}

func (SavedMessage) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "saved_messages",
			Skip:  true,
		},
	}
}
