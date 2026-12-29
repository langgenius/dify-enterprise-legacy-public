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

// MemberGroupJoin holds the schema definition for the MemberGroupJoin entity.
type MemberGroupJoin struct {
	ent.Schema
}

// Fields of the MemberGroupJoin.
func (MemberGroupJoin) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Default(uuid.New),
		field.UUID("member_group_id", uuid.UUID{}),
		field.UUID("account_id", uuid.UUID{}),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

// Edges of the MemberGroupJoin.
func (MemberGroupJoin) Edges() []ent.Edge {
	return nil
}

// Indexes of the MemberGroupJoin.
func (MemberGroupJoin) Indexes() []ent.Index {
	return []ent.Index{
		// Index for querying by member_group_id (finding all members in a group)
		index.Fields("member_group_id"),
		// Index for querying by account_id (finding all groups for a member)
		index.Fields("account_id"),
		// Composite index for efficient lookups (not unique to avoid migration failures with existing data)
		index.Fields("member_group_id", "account_id"),
	}
}

func (MemberGroupJoin) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "member_group_joins",
		},
	}
}
