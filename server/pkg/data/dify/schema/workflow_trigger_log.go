package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type WorkflowTriggerLog struct {
	ent.Schema
}

func (WorkflowTriggerLog) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.String("created_by_role").MaxLen(255),
		field.String("created_by").MaxLen(255),
	}
}

func (WorkflowTriggerLog) Edges() []ent.Edge {
	return nil
}

func (WorkflowTriggerLog) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "workflow_trigger_logs",
			Skip:  true,
		},
	}
}
