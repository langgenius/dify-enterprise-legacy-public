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

const (
	runnerOwnerTypeEnvironment = "environment"
	runnerOwnerTypeDeployment  = "deployment"
)

type Runner struct {
	ent.Schema
}

func (Runner) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.Enum("owner_type").Values(runnerOwnerTypeEnvironment, runnerOwnerTypeDeployment),
		field.UUID("owner_id", uuid.UUID{}),
		field.UUID("environment_id", uuid.UUID{}),
		field.String("endpoint").MaxLen(255).Optional(),
		field.String("join_token_digest").MaxLen(255),
		field.Time("last_connected_at").SchemaType(schemautil.MySQLDateTime6()).Optional().Nillable(),
		// applied_assignment_revision is the assignment revision the runner
		// reported on its last reconcile, the observation instance-state
		// projection holds against a deployment's serving assignment revision.
		field.Int64("applied_assignment_revision").Default(0),
		// applied_regressed_at is when that revision was last seen to move
		// backwards, which is the runner having restarted and reloading its
		// resident set. It is cleared as soon as the revision advances again.
		field.Time("applied_regressed_at").SchemaType(schemautil.MySQLDateTime6()).Optional().Nillable(),
		field.Time("created_at").SchemaType(schemautil.MySQLDateTime6()).Immutable().Default(schemautil.CurrentUTC),
		field.Time("updated_at").SchemaType(schemautil.MySQLDateTime6()).Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

func (Runner) Edges() []ent.Edge {
	return nil
}

func (Runner) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("owner_type", "owner_id").Unique(),
		index.Fields("environment_id"),
	}
}

func (Runner) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "app_deploy_runners",
		},
	}
}
