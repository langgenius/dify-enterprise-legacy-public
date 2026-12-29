package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// User holds the schema definition for the User entity.
type User struct {
	ent.Schema
}

// Fields of the User.
func (User) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.String("name"),
		field.String("email").Unique(),
		field.String("password"),
		field.String("password_salt"),
		field.String("interface_language"),
		field.String("timezone"),
		field.String("status").Default("active").NotEmpty(),
		field.Time("last_active_at").Nillable().Optional(),
		field.Time("created_at"),
		field.Time("updated_at"),
		field.Time("password_changed_at").Optional().Nillable(),
		field.Bool("password_is_temporary").Default(false),
		field.Text("password_strength_cipher").Optional().Nillable(),
	}
}

// Edges of the User.
func (User) Edges() []ent.Edge {
	return nil
}

// Indexes of the User.
func (User) Indexes() []ent.Index {
	return []ent.Index{
		// Index for filtering by status (common query pattern)
		index.Fields("status"),
		// Index for ordering by created_at (common query pattern)
		index.Fields("created_at"),
	}
}

func (User) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "sys_users",
		},
	}
}
