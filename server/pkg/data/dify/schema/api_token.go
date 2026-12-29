package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// dify document
type DifyApiToken struct {
	ent.Schema
}

func (DifyApiToken) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("app_id", uuid.UUID{}).Optional(),
		field.UUID("tenant_id", uuid.UUID{}).Optional(),
		field.String("type").MaxLen(16),
		field.String("token").MaxLen(255),
		field.Time("last_used_at").Optional(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
	}
}

func (DifyApiToken) Edges() []ent.Edge {
	return nil
}

func (DifyApiToken) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "api_tokens",
			Skip:  true,
		},
	}
}
