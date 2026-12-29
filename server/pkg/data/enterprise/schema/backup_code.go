package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// BackupCode holds the schema definition for the BackupCode entity.
type BackupCode struct {
	ent.Schema
}

// Fields of the BackupCode.
func (BackupCode) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.String("code").Comment("The backup code."),
		field.Bool("used").Comment("The backup code is used or not."),
		field.Time("created_at").Immutable().Comment("The time when the backup code is created."),
		field.Time("used_at").Optional().Comment("The time when the backup code is used."),
		field.UUID("user_id", uuid.UUID{}).Comment("The user ID that this backup code belongs to."),
	}
}

// Edges of the BackupCode.
func (BackupCode) Edges() []ent.Edge {
	return nil
}

func (BackupCode) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "mfa_backup_codes",
		},
	}
}
