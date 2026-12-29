package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type WorkflowAppLog struct {
	ent.Schema
}

func (WorkflowAppLog) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("app_id", uuid.UUID{}),
		field.UUID("workflow_id", uuid.UUID{}),
		field.UUID("workflow_run_id", uuid.UUID{}),
		field.String("created_from").MaxLen(255),
		field.String("created_by_role").MaxLen(255),
		field.UUID("created_by", uuid.UUID{}),
		field.Time("created_at"),
	}
}

func (WorkflowAppLog) Edges() []ent.Edge {
	return nil
}

func (WorkflowAppLog) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "workflow_app_logs", Skip: true},
	}
}
