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

type Deployment struct {
	ent.Schema
}

func (Deployment) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("app_id", uuid.UUID{}),
		field.UUID("environment_id", uuid.UUID{}),
		field.UUID("serving_revision_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("candidate_revision_id", uuid.UUID{}).Optional().Nillable(),
		field.Enum("admission").Values("OPEN", "CLOSED"),
		field.Int64("generation"),
		// serving_assignment_revision records the environment AssignmentRevision
		// written by the apply transaction, so instance-state projection can tell
		// a runner that lags behind the serving revision from one that holds it.
		field.Int64("serving_assignment_revision").Default(0),
		// isolated_cpu is this deployment's share of its environment's CPU pool.
		// It is only meaningful for isolated environments, where every deployment
		// gets its own runners; a shared environment's deployments all run on the
		// one environment-level runner and never read this. Not nullable: an
		// unset share cannot be summed, and the sum is the whole invariant.
		field.Int64("isolated_cpu").GoType(appdeploy.MilliCPU(0)),
		// max_memory_mib is the ceiling for this deployment's own runner. Unset
		// leaves it sized from isolated_cpu.
		field.Int64("max_memory_mib").Optional().Nillable().Positive(),
		// serving_report_* is the runner's last residency report for the serving
		// revision, an observation the console projection reads and the control
		// loop never does. serving_report_revision_id keys presence: a report
		// naming a revision that is no longer serving is ignored on read.
		field.UUID("serving_report_revision_id", uuid.UUID{}).Optional().Nillable(),
		field.Enum("serving_report_residency").Values("resident", "loading", "failed").Optional(),
		field.String("serving_report_failure_stage").MaxLen(64).Optional(),
		// MaxLen counts bytes while the writer truncates to appdeploy.FailureMessageLimit
		// runes, leaving room for multi-byte characters.
		field.String("serving_report_message").MaxLen(4096).Optional(),
		field.Time("serving_reported_at").SchemaType(schemautil.MySQLDateTime6()).Optional().Nillable(),
		field.Time("created_at").SchemaType(schemautil.MySQLDateTime6()).Immutable().Default(schemautil.CurrentUTC),
		field.Time("updated_at").SchemaType(schemautil.MySQLDateTime6()).Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

func (Deployment) Edges() []ent.Edge {
	return nil
}

func (Deployment) Indexes() []ent.Index {
	return []ent.Index{
		// Serves the pool aggregate, the largest-shares read, and every write
		// path that sums or lists an environment.
		index.Fields("environment_id", "isolated_cpu"),
		index.Fields("tenant_id", "app_id", "environment_id").Unique(),
	}
}

func (Deployment) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "app_deploy_deployments",
		},
	}
}
