package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// MemberGroupClosure holds the schema definition for the MemberGroupClosure entity.
type MemberGroupClosure struct {
	ent.Schema
}

// Fields of the MemberGroupClosure.
func (MemberGroupClosure) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Default(uuid.New),
		field.UUID("ancestor_group_id", uuid.UUID{}),
		field.UUID("descendant_group_id", uuid.UUID{}),
		field.Int("depth").Positive(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

// Edges of the MemberGroupClosure.
func (MemberGroupClosure) Edges() []ent.Edge {
	return nil
}

func (MemberGroupClosure) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "member_group_closures",
		},
	}
}
