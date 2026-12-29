package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

type RevisionEnvValue struct {
	ent.Schema
}

func (RevisionEnvValue) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.UUID("revision_id", uuid.UUID{}),
		// template_id scopes the value to the workflow tool template that
		// configured it, and is empty for the deployed workflow itself.
		field.String("template_id").MaxLen(64).Default(""),
		field.String("key").MaxLen(255).SchemaType(schemautil.MySQLCaseSensitiveVarchar(255)),
		field.Enum("value_type").GoType(appdeploy.EnvVarValueType("")),
		field.Enum("value_source").GoType(appdeploy.EnvVarValueSource("")),
		field.Text("plaintext_value").Optional(),
		field.Bytes("encrypted_value").SchemaType(schemautil.MySQLLongBlob()).Sensitive().Optional(),
		field.String("masked_value").MaxLen(255).Optional(),
		field.String("plugin_unique_identifier").MaxLen(255).Optional(),
		field.Time("created_at").SchemaType(schemautil.MySQLDateTime6()).Immutable().Default(schemautil.CurrentUTC),
	}
}

func (RevisionEnvValue) Edges() []ent.Edge {
	return nil
}

func (RevisionEnvValue) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("revision_id", "template_id", "key").Unique(),
	}
}

func (RevisionEnvValue) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "app_deploy_revision_env_values",
		},
	}
}
