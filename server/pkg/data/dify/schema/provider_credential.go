package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

type DifyProviderCredential struct {
	ent.Schema
}

func (DifyProviderCredential) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Default(uuid.New),
		field.String("tenant_id").NotEmpty(),
		field.String("provider_name").NotEmpty(),
		field.String("credential_name").NotEmpty(),
		field.Text("encrypted_config").NotEmpty(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC),
	}
}

func (DifyProviderCredential) Edges() []ent.Edge {
	return nil
}

func (DifyProviderCredential) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "provider_credentials",
			Skip:  true,
		},
	}
}
