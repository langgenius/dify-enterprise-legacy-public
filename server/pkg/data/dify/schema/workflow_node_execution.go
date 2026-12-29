package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type WorkflowNodeExecution struct {
	ent.Schema
}

func (WorkflowNodeExecution) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.String("created_by_role").MaxLen(255),
		field.UUID("created_by", uuid.UUID{}),
	}
}

func (WorkflowNodeExecution) Edges() []ent.Edge {
	return nil
}

func (WorkflowNodeExecution) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "workflow_node_executions",
			Skip:  true,
		},
	}
}
