package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// Credential_Policy holds the schema definition for the Credential_Policy entity.
type Credential_Policy struct {
	ent.Schema
}

// Fields of the Credential_Policy.
func (Credential_Policy) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.Bool("allow_tools_use_custom_token"),
		field.Strings("except_tool_plugins").Optional(),
		field.Bool("allow_models_use_custom_token"),
		field.Strings("except_model_plugins").Optional(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

// Edges of the Credential_Policy.
func (Credential_Policy) Edges() []ent.Edge {
	return nil
}
