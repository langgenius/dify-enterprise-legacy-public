package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// UserMFASetting holds the schema definition for the UserMFASetting entity.
type UserMFASetting struct {
	ent.Schema
}

// Fields of the UserMFASetting.
func (UserMFASetting) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.Bool("enabled").Default(false),
		field.UUID("user_id", uuid.UUID{}).Comment("The user ID that this MFA setting belongs to."),
	}
}

// Edges of the UserMFASetting.
func (UserMFASetting) Edges() []ent.Edge {
	return nil
}

func (UserMFASetting) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "user_mfa_settings",
		},
	}
}
