package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type MessageAnnotation struct {
	ent.Schema
}

func (MessageAnnotation) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("app_id", uuid.UUID{}),
		field.UUID("account_id", uuid.UUID{}),
	}
}

func (MessageAnnotation) Edges() []ent.Edge {
	return nil
}

func (MessageAnnotation) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "message_annotations",
			Skip:  true,
		},
	}
}
