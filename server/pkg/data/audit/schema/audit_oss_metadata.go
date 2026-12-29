package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// AuditOSSMetadata holds the schema definition for the AuditOSSMetadata entity.
type AuditOSSMetadata struct {
	ent.Schema
}

// Fields of the AuditOSSMetadata.
func (AuditOSSMetadata) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.String("name").Comment("The key/name of the OSS resource, e.g., 'audit_logs_20231001.json.zst'."),
		field.Int("rows").Comment("The number of rows in the OSS resource"),
		field.Time("from").Comment("The start time of the logs in this OSS resource, e.g., '2023-10-01 00:00:00'."),
		field.Time("to").Comment("The end time of the logs in this OSS resource, e.g., '2023-10-01 23:59:59'."),
		field.Time("created_at").Default(schemautil.CurrentUTC).Comment("The time when the resource lookup was created."),
	}
}

// Edges of the AuditOSSMetadata.
func (AuditOSSMetadata) Edges() []ent.Edge {
	return nil
}

func (AuditOSSMetadata) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "audit_oss_metadata"},
	}
}
