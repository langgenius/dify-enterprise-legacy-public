package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type WorkflowWebhookTrigger struct {
	ent.Schema
}

func (WorkflowWebhookTrigger) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("created_by", uuid.UUID{}),
	}
}

func (WorkflowWebhookTrigger) Edges() []ent.Edge {
	return nil
}

func (WorkflowWebhookTrigger) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "workflow_webhook_triggers",
			Skip:  true,
		},
	}
}
