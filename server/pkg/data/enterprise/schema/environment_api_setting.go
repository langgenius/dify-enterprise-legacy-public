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

type EnvironmentAPISetting struct {
	ent.Schema
}

func (EnvironmentAPISetting) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("app_id", uuid.UUID{}),
		field.UUID("environment_id", uuid.UUID{}),
		field.Bool("enabled").Default(false),
		field.Int64("generation").NonNegative().Default(0),
		field.Time("created_at").SchemaType(schemautil.MySQLDateTime6()).Immutable().Default(schemautil.CurrentUTC),
		field.Time("updated_at").SchemaType(schemautil.MySQLDateTime6()).Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

func (EnvironmentAPISetting) Edges() []ent.Edge {
	return nil
}

func (EnvironmentAPISetting) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "app_id", "environment_id").Unique(),
	}
}

func (EnvironmentAPISetting) Annotations() []entschema.Annotation {
	return []entschema.Annotation{entsql.Annotation{Table: "app_deploy_environment_api_settings"}}
}
