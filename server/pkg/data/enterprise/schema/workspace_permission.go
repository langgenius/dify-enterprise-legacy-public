package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// WorkspacePermission holds the schema definition for the WorkspacePermission entity.
type WorkspacePermission struct {
	ent.Schema
}

// Fields of the WorkspacePermission.
func (WorkspacePermission) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Default(uuid.New),
		field.UUID("workspace_id", uuid.UUID{}).Unique(),
		field.Bool("allow_member_invite").Default(true),
		field.Bool("allow_owner_transfer").Default(true),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

// Edges of the WorkspacePermission.
func (WorkspacePermission) Edges() []ent.Edge {
	return nil
}

func (WorkspacePermission) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "workspace_permissions",
		},
	}
}
