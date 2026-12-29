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

type DeploymentArtifact struct {
	ent.Schema
}

func (DeploymentArtifact) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}).Immutable(),
		field.UUID("app_id", uuid.UUID{}).Immutable(),
		field.String("kind").MaxLen(255).Immutable(),
		field.Bytes("dsl").SchemaType(schemautil.MySQLLongBlob()).Immutable(),
		field.String("dsl_hash").MaxLen(255).Immutable(),
		field.JSON("env_vars", []appdeploy.EnvVarDeclaration{}).Immutable(),
		field.JSON("credentials", []appdeploy.CredentialSlot{}).Immutable(),
		field.JSON("workflow_templates", []appdeploy.WorkflowTemplate{}).Optional().Immutable(),
		field.JSON("workflow_tool_bindings", []appdeploy.WorkflowToolBinding{}).
			StorageKey("workflow_call_sites").
			Optional().
			Immutable(),
		field.String("digest").MaxLen(255).Immutable(),
		field.Time("created_at").SchemaType(schemautil.MySQLDateTime6()).Immutable().Default(schemautil.CurrentUTC),
	}
}

func (DeploymentArtifact) Edges() []ent.Edge {
	return nil
}

func (DeploymentArtifact) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "app_id", "digest").Unique(),
	}
}

func (DeploymentArtifact) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "app_deploy_artifacts",
		},
	}
}
