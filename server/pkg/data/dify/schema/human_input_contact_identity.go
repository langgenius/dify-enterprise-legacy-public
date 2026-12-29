package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// HumanInputContactIdentity mirrors the table managed by Dify's Alembic
// migration e8b4a1c6d920.
type HumanInputContactIdentity struct {
	ent.Schema
}

func (HumanInputContactIdentity) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}),
		field.Enum("subject_type").Values("account", "external"),
		field.UUID("account_id", uuid.UUID{}).Optional().Nillable().Unique(),
		field.Time("created_at"),
		field.Time("updated_at"),
	}
}

func (HumanInputContactIdentity) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "human_input_contact_identities",
			Skip:  true,
		},
	}
}
