package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type ToolWorkflowProvider struct {
	ent.Schema
}

func (ToolWorkflowProvider) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("user_id", uuid.UUID{}),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("app_id", uuid.UUID{}),
		field.String("version"),
		field.Text("parameter_configuration"),
	}
}

func (ToolWorkflowProvider) Edges() []ent.Edge {
	return nil
}

func (ToolWorkflowProvider) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "tool_workflow_providers",
			Skip:  true,
		},
	}
}
