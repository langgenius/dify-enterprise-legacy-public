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

// ApiKey holds the schema definition for the ApiKey entity.
type ApiKey struct {
	ent.Schema
}

func (ApiKey) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("app_id", uuid.UUID{}),
		field.UUID("environment_id", uuid.UUID{}),
		field.String("name").MaxLen(128),
		field.String("token").MaxLen(255).Sensitive().Unique(),
		field.Time("last_used_at").SchemaType(schemautil.MySQLDateTime6()).Optional().Nillable(),
		field.UUID("created_by", uuid.UUID{}),
		field.Time("created_at").SchemaType(schemautil.MySQLDateTime6()).Immutable().Default(schemautil.CurrentUTC),
	}
}

func (ApiKey) Edges() []ent.Edge {
	return nil
}

func (ApiKey) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("app_id", "environment_id"),
	}
}

func (ApiKey) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "app_deploy_api_keys",
		},
	}
}
