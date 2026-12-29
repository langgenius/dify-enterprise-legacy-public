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

type DeploymentRevision struct {
	ent.Schema
}

func (DeploymentRevision) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.UUID("deployment_id", uuid.UUID{}),
		field.UUID("operation_id", uuid.UUID{}).Immutable(),
		field.Enum("status").GoType(appdeploy.RevisionStatus("")),
		field.UUID("artifact_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("source_version_id", uuid.UUID{}).Optional().Nillable(),
		field.String("kind").MaxLen(255).Optional(),
		field.Int("memory_message_limit").Optional().Nillable(),
		field.JSON("file_policy", &appdeploy.FilePolicy{}).Optional(),
		field.Int64("serving_assignment_generation").StorageKey("serving_generation").Optional().Nillable(),
		field.Time("created_at").SchemaType(schemautil.MySQLDateTime6()).Immutable().Default(schemautil.CurrentUTC),
		field.Time("finalized_at").SchemaType(schemautil.MySQLDateTime6()).Optional().Nillable(),
	}
}

func (DeploymentRevision) Edges() []ent.Edge {
	return nil
}

func (DeploymentRevision) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operation_id").Unique(),
		index.Fields("deployment_id", "created_at", "id"),
		index.Fields("status", "created_at", "id"),
	}
}

func (DeploymentRevision) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "app_deploy_revisions",
		},
	}
}
