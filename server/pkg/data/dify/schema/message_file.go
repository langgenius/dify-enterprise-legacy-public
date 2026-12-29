package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// MessageFile holds the schema definition for the message_files table.
// Extracted from /Users/gareth/Documents/Code/dify/api/models/model.py:1385
type MessageFile struct {
	ent.Schema
}

func (MessageFile) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("message_id", uuid.UUID{}),
		field.String("created_by_role").MaxLen(255),
		field.UUID("created_by", uuid.UUID{}),
	}
}

func (MessageFile) Edges() []ent.Edge {
	return nil
}

func (MessageFile) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "message_files",
			Skip:  true,
		},
	}
}
