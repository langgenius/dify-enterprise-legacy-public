package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// Conversation holds the schema definition for the conversations table.
// Extracted from /Users/gareth/Documents/Code/dify/api/models/model.py:634
type Conversation struct {
	ent.Schema
}

func (Conversation) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("app_id", uuid.UUID{}),
		field.UUID("from_account_id", uuid.UUID{}).Optional().Nillable(),
	}
}

func (Conversation) Edges() []ent.Edge {
	return nil
}

func (Conversation) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "conversations",
			Skip:  true,
		},
	}
}
