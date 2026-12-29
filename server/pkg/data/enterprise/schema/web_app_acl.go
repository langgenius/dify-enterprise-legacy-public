package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// WebAppACL holds the schema definition for the WebAppACL entity.
type WebAppACL struct {
	ent.Schema
}

// Fields of the WebAppACL.
func (WebAppACL) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Default(uuid.New),
		field.UUID("app_id", uuid.UUID{}),
		field.String("app_code"),
		field.UUID("subject_id", uuid.UUID{}),
		field.Enum("subject_type").GoType(access.SubjectType("")),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

// Edges of the WebAppACL.
func (WebAppACL) Edges() []ent.Edge {
	return nil
}

func (WebAppACL) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			// for compatibility
			Table: "web_app_ac_ls",
		},
	}
}
