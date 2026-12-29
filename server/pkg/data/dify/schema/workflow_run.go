package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type WorkflowRun struct {
	ent.Schema
}

func (WorkflowRun) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("app_id", uuid.UUID{}),
		field.UUID("workflow_id", uuid.UUID{}),
		field.String("type").MaxLen(255),
		field.String("triggered_from").MaxLen(255),
		field.String("status").MaxLen(255),
		field.Text("error").Optional().Nillable(),
		field.Float("elapsed_time").Default(0),
		field.Int64("total_tokens").Default(0),
		field.Int32("total_steps").Optional().Default(0),
		field.String("created_by_role").MaxLen(255),
		field.UUID("created_by", uuid.UUID{}),
		field.Time("created_at"),
	}
}

func (WorkflowRun) Edges() []ent.Edge {
	return nil
}

func (WorkflowRun) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "workflow_runs",
			Skip:  true,
		},
	}
}
