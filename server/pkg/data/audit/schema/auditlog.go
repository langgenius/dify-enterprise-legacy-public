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

// AuditLog holds the schema definition for the AuditLog entity.
type AuditLog struct {
	ent.Schema
}

// Fields of the AuditLog.
func (AuditLog) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.UUID("operator_id", uuid.UUID{}).Immutable().Comment("The ID of the operator (user, system, etc.) that performed the action."),
		field.String("operator_name").Optional().Immutable().Comment("The name of the operator (user, system, etc.) that performed the action."),
		field.Int32("operator_type").Immutable().Optional().Comment("The type of the operator (member, system, etc.)."),
		field.UUID("workspace_id", uuid.UUID{}).Optional().Immutable().Comment("The ID of the workspace where the action took place."),
		field.String("workspace_name").Optional().Immutable().Comment("The name of the workspace where the action took place."),
		field.Int32("resource_type").Optional().Immutable().Comment("The type of the resource."),
		field.Int32("operation_type").Optional().Immutable().Comment("The type of operation."),
		field.UUID("resource_id", uuid.UUID{}).Optional().Immutable().Comment("The ID of the resource that was acted upon."),
		field.String("resource_name").Optional().Immutable().Comment("The name of the resource that was acted upon."),
		field.UUID("parent_resource_id", uuid.UUID{}).Optional().Immutable().Comment("The ID of the parent resource, if applicable."),
		field.String("parent_resource_name").Optional().Immutable().Comment("The name of the parent resource, if applicable."),
		field.String("ip_address").Optional().Immutable().Comment("The IP address from which the action was performed."),
		field.JSON("extras", map[string]any{}).Optional().Comment("Additional information related to the action, stored as a JSON object."),
		field.Time("operated_at").Optional().Immutable().Comment("The timestamp when the action was performed."),
		field.Time("created_at").Immutable().Default(schemautil.CurrentUTC),
	}
}

// Edges of the AuditLog.
func (AuditLog) Edges() []ent.Edge {
	return nil
}

func (AuditLog) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operated_at", "id"),
	}
}

func (AuditLog) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "audit_logs"},
	}
}
