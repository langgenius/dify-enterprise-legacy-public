package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

type DifyBuiltinToolProvider struct {
	ent.Schema
}

func (DifyBuiltinToolProvider) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Default(uuid.New),
		field.String("name").NotEmpty().Default("API KEY 1"),
		field.String("tenant_id").Optional(),
		field.String("user_id").NotEmpty(),
		field.String("provider").NotEmpty(),
		field.String("encrypted_credentials").Optional(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC),
		field.Bool("is_default").Default(false),
		field.String("credential_type").Default("api-key"),
		field.Int64("expires_at").Default(-1),
	}
}

func (DifyBuiltinToolProvider) Edges() []ent.Edge {
	return nil
}

func (DifyBuiltinToolProvider) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "tool_builtin_providers",
			Skip:  true,
		},
	}
}
