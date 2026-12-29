package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

type AppRunnerLog struct {
	ent.Schema
}

func (AppRunnerLog) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.Time("timestamp").SchemaType(schemautil.MySQLDateTime6()).Default(schemautil.CurrentUTC),
		field.String("trace_id").Default(""),
		field.String("workflow_status").Default(""),
		field.Float("workflow_duration_seconds").Default(0),
		field.Int64("workflow_total_tokens").Default(0),
		field.UUID("app_id", uuid.UUID{}),
		field.String("tenant_id").Default(""),
		field.String("environment_id").Default(""),
		field.String("deployment_id").Default(""),
		field.String("revision_id").Default(""),
		field.String("created_by").Default(""),
		field.String("created_by_role").Default(""),
		field.String("invoke_from").Optional().Nillable(),
		field.Text("workflow_error").Default(""),
		// Optional lets Ent omit this column from INSERT statements so the
		// database clock, rather than the collector clock, owns the value.
		// The field is not Nillable, so generated writers cannot set NULL.
		field.Time("created_at").
			SchemaType(schemautil.MySQLDateTime6()).
			Optional().
			Immutable().
			Annotations(entsql.DefaultExprs(map[string]string{
				dialect.MySQL:    "CURRENT_TIMESTAMP(6)",
				dialect.Postgres: "CURRENT_TIMESTAMP",
				dialect.SQLite:   "CURRENT_TIMESTAMP",
			})),
	}
}

func (AppRunnerLog) Edges() []ent.Edge {
	return nil
}

func (AppRunnerLog) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("timestamp", "id"),
		index.Fields("environment_id", "timestamp", "id"),
		index.Fields("deployment_id", "timestamp", "id"),
		index.Fields("tenant_id", "timestamp", "id"),
		index.Fields("app_id", "timestamp", "id"),
		index.Fields("created_at", "id"),
		index.Fields("created_by"),
	}
}

func (AppRunnerLog) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "app_deploy_runner_logs",
			Checks: map[string]string{
				"app_runner_logs_created_at_not_null": "created_at IS NOT NULL",
			},
		},
	}
}
