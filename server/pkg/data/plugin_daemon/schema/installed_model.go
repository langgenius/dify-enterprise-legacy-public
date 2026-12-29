package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// AIModelInstallation holds the schema definition for the AIModelInstallation entity.
// This corresponds to the ai_model_installations table for model plugins.
type AIModelInstallation struct {
	ent.Schema
}

// Fields of the AIModelInstallation.
func (AIModelInstallation) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New).
			Unique(),
		field.Time("created_at").
			Default(schemautil.CurrentUTC).
			Optional(),
		field.Time("updated_at").
			Default(schemautil.CurrentUTC).
			UpdateDefault(schemautil.CurrentUTC).
			Optional(),
		field.String("provider").
			MaxLen(127).
			NotEmpty(),
		field.UUID("tenant_id", uuid.UUID{}),
		field.String("plugin_unique_identifier").
			MaxLen(255).
			Optional(),
		field.String("plugin_id").
			MaxLen(255).
			Optional(),
	}
}

// Edges of the AIModelInstallation.
func (AIModelInstallation) Edges() []ent.Edge {
	return nil
}

// Indexes of the AIModelInstallation.
func (AIModelInstallation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("plugin_id"),
		index.Fields("plugin_unique_identifier"),
		index.Fields("tenant_id"),
		index.Fields("provider"),
	}
}

func (AIModelInstallation) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "ai_model_installations"},
	}
}
