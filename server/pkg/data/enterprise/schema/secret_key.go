package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// SecretKey holds the schema definition for the SecretKey entity.
type SecretKey struct {
	ent.Schema
}

// Fields of the SecretKey.
func (SecretKey) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.String("name").
			Unique().
			NotEmpty().
			MaxLen(255),
		field.Time("created_at").
			Immutable().
			Annotations(
				entsql.Default("CURRENT_TIMESTAMP"),
			),
		field.Time("last_active_at").
			Annotations(
				entsql.Default("CURRENT_TIMESTAMP"),
			),
		field.String("hashed_secret_key").
			Optional().
			MaxLen(255),
		field.String("masked_secret_key").
			Optional().
			MaxLen(255),
	}
}

// Edges of the SecretKey.
func (SecretKey) Edges() []ent.Edge {
	return nil
}

func (SecretKey) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "secret_keys",
		},
	}
}
