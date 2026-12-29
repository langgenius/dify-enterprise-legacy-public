package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// TOTP holds the schema definition for the TOTP entity.
type TOTP struct {
	ent.Schema
}

// Fields of the TOTP.
func (TOTP) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.String("secret").Comment("The TOTP secret."),
		field.Enum("status").Values("pending", "active").Default("pending").Comment("The TOTP status."),
		field.Time("created_at").Immutable().Default(schemautil.CurrentUTC),
		field.UUID("user_id", uuid.UUID{}).Comment("The user ID that this TOTP belongs to."),
	}
}

// Edges of the TOTP.
func (TOTP) Edges() []ent.Edge {
	return nil
}

func (TOTP) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "mfa_totps",
		},
	}
}
