package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// MemberGroup holds the schema definition for the MemberGroup entity.
type MemberGroup struct {
	ent.Schema
}

// Fields of the MemberGroup.
func (MemberGroup) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Default(uuid.New),
		field.String("name").NotEmpty(),
		field.Int("sort_order").NonNegative(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

// Edges of the MemberGroup.
func (MemberGroup) Edges() []ent.Edge {
	return nil
}

// Indexes of the MemberGroup.
func (MemberGroup) Indexes() []ent.Index {
	return []ent.Index{
		// Index for searching by group name
		index.Fields("name"),
		// Index for ordering by sort_order
		index.Fields("sort_order"),
	}
}

func (MemberGroup) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "member_groups",
		},
	}
}
