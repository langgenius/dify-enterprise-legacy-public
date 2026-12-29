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

type DeploymentOperation struct {
	ent.Schema
}

func (DeploymentOperation) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable(),
		field.UUID("tenant_id", uuid.UUID{}).Immutable(),
		field.String("tenant_name").MaxLen(255).Immutable(),
		field.Enum("operator_type").Values("account", "service_account", "system", "dashboard_account").Immutable(),
		field.UUID("operator_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.String("operator_name").MaxLen(255).Optional().Nillable().Immutable(),
		field.UUID("app_id", uuid.UUID{}).Immutable(),
		field.String("app_name").MaxLen(255).Immutable(),
		field.UUID("environment_id", uuid.UUID{}).Immutable(),
		field.String("environment_name").MaxLen(255).Optional().Nillable(),
		field.UUID("source_version_id", uuid.UUID{}).Immutable(),
		field.String("source_version").MaxLen(255).Optional().Nillable(),
		// A name is editable, so this copy is the label for a version that has been
		// deleted, never the display source while the version still exists.
		field.String("source_version_name").MaxLen(255).Optional().Nillable(),
		// A version's number never changes and is never reused, so snapshotting it
		// is safe and keeps #N readable after the version itself is deleted. Null
		// for versions published before Dify numbered them.
		field.Int32("source_version_number").Optional().Nillable(),
		// The hash of the DSL that was deployed, which tells two versions apart
		// when they share a name.
		field.String("source_dsl_hash").MaxLen(255).Optional().Nillable(),
		field.Enum("operation_type").Values("deploy", "undeploy").Immutable(),
		field.Enum("status").Values("processing", "deploying", "succeeded", "failed"),
		field.Enum("failure_code").Values(
			"DEPLOYMENT_IN_PROGRESS",
			"NOTHING_TO_UNDEPLOY",
			"DEPLOYMENT_STATE_CHANGED",
			"APPLICATION_UNAVAILABLE",
			"TARGET_ENVIRONMENT_UNAVAILABLE",
			"TARGET_ENVIRONMENT_REMOVED",
			"TARGET_ENVIRONMENT_INVALID",
			"TARGET_ENVIRONMENT_ACCESS_DENIED",
			"VERSION_UNAVAILABLE",
			"VERSION_NOT_DEPLOYABLE",
			"REQUIRED_CONFIGURATION_MISSING",
			"DEPLOYMENT_CONFIGURATION_INVALID",
			"CREDENTIAL_UNAVAILABLE",
			"RUNTIME_UNAVAILABLE",
			"DEPLOYMENT_TIMEOUT",
			"DEPLOYMENT_INTERRUPTED",
			"INTERNAL_ERROR",
			"ENVIRONMENT_CPU_POOL_EXHAUSTED",
			"APP_RUNNER_ENV_CPU_LIMIT_EXCEEDED",
		).Optional().Nillable(),
		// MaxLen counts bytes while the writer truncates to appdeploy.FailureMessageLimit
		// runes, so the column has to hold the widest encoding of that many.
		field.String("failure_message").MaxLen(4096).Optional().Nillable(),
		field.Time("requested_at").SchemaType(schemautil.MySQLDateTime6()).Immutable(),
		field.Time("started_at").SchemaType(schemautil.MySQLDateTime6()).Optional().Nillable(),
		field.Time("finalized_at").SchemaType(schemautil.MySQLDateTime6()).Optional().Nillable(),
	}
}

func (DeploymentOperation) Edges() []ent.Edge {
	return nil
}

func (DeploymentOperation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("requested_at", "id"),
		index.Fields("tenant_id", "requested_at", "id"),
		index.Fields("tenant_id", "app_id", "environment_id", "requested_at", "id"),
		index.Fields("app_id", "requested_at", "id"),
		index.Fields("environment_id", "requested_at", "id"),
		index.Fields("operator_id", "requested_at", "id"),
		index.Fields("status", "requested_at", "id"),
		index.Fields("status", "started_at", "id"),
		index.Fields("status", "failure_code", "requested_at", "id"),
	}
}

func (DeploymentOperation) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "app_deploy_operations",
		},
	}
}
