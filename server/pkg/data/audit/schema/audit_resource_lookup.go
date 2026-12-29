package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// AuditResourceLookup holds the schema definition for the AuditResourceLookup entity.
type AuditResourceLookup struct {
	ent.Schema
}

// Fields of the AuditResourceLookup.
func (AuditResourceLookup) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.String("subject_id").NotEmpty().Comment("The ID of the subject (user, system, etc.) that this resource belongs to."),
		field.String("subject_name").NotEmpty().Comment("The name of the subject (user, system, etc.) that this resource belongs to."),
		field.String("tenant_id").Optional().Comment("The ID of the tenant that this resource belongs to."),
		field.String("tenant_name").Optional().Comment("The name of the tenant that this resource belongs to."),
		field.String("parent_id").Optional().Comment("The ID of the parent resource, if applicable."),
		field.String("parent_name").Optional().Comment("The name of the parent resource"),
		field.String("scope").NotEmpty().Comment("The scope of the resource, e.g., 'workspace', 'system', etc."),
		field.Time("created_at").Default(schemautil.CurrentUTC).Immutable().Comment("The time when the resource lookup was created."),
	}
}

// Edges of the AuditResourceLookup.
func (AuditResourceLookup) Edges() []ent.Edge {
	return nil
}

func (AuditResourceLookup) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "audit_resource_lookups"},
	}
}
