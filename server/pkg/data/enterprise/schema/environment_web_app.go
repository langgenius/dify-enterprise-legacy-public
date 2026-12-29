package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

type EnvironmentWebAppSetting struct {
	ent.Schema
}

func (EnvironmentWebAppSetting) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("app_id", uuid.UUID{}),
		field.UUID("environment_id", uuid.UUID{}),
		field.String("app_code").MaxLen(64).Unique(),
		field.Bool("enabled").Default(false),
		field.Enum("access_mode").GoType(access.Mode("")),
		field.Time("created_at").SchemaType(schemautil.MySQLDateTime6()).Immutable().Default(schemautil.CurrentUTC),
		field.Time("updated_at").SchemaType(schemautil.MySQLDateTime6()).Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

func (EnvironmentWebAppSetting) Edges() []ent.Edge {
	return nil
}

func (EnvironmentWebAppSetting) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "app_id", "environment_id").Unique(),
	}
}

func (EnvironmentWebAppSetting) Annotations() []entschema.Annotation {
	return []entschema.Annotation{entsql.Annotation{Table: "app_deploy_environment_web_app_settings"}}
}

type EnvironmentWebAppACL struct {
	ent.Schema
}

func (EnvironmentWebAppACL) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.UUID("web_app_setting_id", uuid.UUID{}),
		field.Enum("subject_type").GoType(access.SubjectType("")),
		field.UUID("subject_id", uuid.UUID{}),
		field.Time("created_at").SchemaType(schemautil.MySQLDateTime6()).Immutable().Default(schemautil.CurrentUTC),
	}
}

func (EnvironmentWebAppACL) Edges() []ent.Edge {
	return nil
}

func (EnvironmentWebAppACL) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("web_app_setting_id"),
		index.Fields("web_app_setting_id", "subject_type", "subject_id").Unique(),
	}
}

func (EnvironmentWebAppACL) Annotations() []entschema.Annotation {
	return []entschema.Annotation{entsql.Annotation{Table: "environment_web_app_acls"}}
}
