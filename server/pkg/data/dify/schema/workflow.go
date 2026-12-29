package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// DifyWorkflow holds the schema definition for the DifyWorkflow entity.
type Workflow struct {
	ent.Schema
}

// Fields of the DifyWorkflow.
func (Workflow) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("app_id", uuid.UUID{}),
		field.String("type"),
		field.String("version"),
		field.Int32("version_number").Optional().Nillable(),
		field.String("graph"),
		field.String("marked_name").Optional(),
		field.String("marked_comment").Optional(),
		field.Text("environment_variables").Optional(),
		field.UUID("created_by", uuid.UUID{}),
		field.Time("created_at"),
		field.UUID("updated_by", uuid.UUID{}).Optional(),
		field.Time("updated_at"),
	}
}

// Edges of the DifyWorkflow.
func (Workflow) Edges() []ent.Edge {
	return nil
}

func (Workflow) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "workflows",
			Skip:  true,
		},
	}
}
