package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type PinnedConversation struct {
	ent.Schema
}

func (PinnedConversation) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("app_id", uuid.UUID{}),
		field.String("created_by_role").MaxLen(255).Default("end_user"),
		field.UUID("created_by", uuid.UUID{}),
	}
}

func (PinnedConversation) Edges() []ent.Edge {
	return nil
}

func (PinnedConversation) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "pinned_conversations",
			Skip:  true,
		},
	}
}
