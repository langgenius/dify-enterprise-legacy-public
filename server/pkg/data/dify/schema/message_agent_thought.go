package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type MessageAgentThought struct {
	ent.Schema
}

func (MessageAgentThought) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("message_id", uuid.UUID{}),
		field.String("created_by_role").MaxLen(255),
		field.UUID("created_by", uuid.UUID{}),
	}
}

func (MessageAgentThought) Edges() []ent.Edge {
	return nil
}

func (MessageAgentThought) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "message_agent_thoughts",
			Skip:  true,
		},
	}
}
