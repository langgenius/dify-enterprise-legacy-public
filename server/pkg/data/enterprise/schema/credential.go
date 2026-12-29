package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// Credential holds the schema definition for the Credential entity.
type Credential struct {
	ent.Schema
}

// Fields of the Credential.
func (Credential) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.String("display_name").MaxLen(255),
		field.String("plugin_name").MaxLen(255),
		field.String("plugin_version").MaxLen(255),
		field.String("plugin_id").MaxLen(255),
		field.String("plugin_icon").Optional(),
		field.String("plugin_icon_dark").Optional(),
		field.JSON("plugin_args", map[string]any{}).Optional(),
		field.JSON("custom_model_args", map[string]any{}).Optional(),
		field.Text("encrypted_token"),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
		field.Enum("general_model").Values(GeneralModelGeneral, GeneralModelCustomer, GeneralModelUnspecified).Default(GeneralModelUnspecified),
		field.Enum("type").Values(CredentialTypeModel, CredentialTypePlugin),
		field.Bool("is_all_tenant").Default(false),
		// Operation markers let the job worker recover a committed credential write.
		field.String("provisioning_hash").Optional().MaxLen(64),
		field.String("last_rotation_operation").Optional().MaxLen(36),
		field.String("last_rotation_hash").Optional().MaxLen(64),
	}
}

// Edges of the Credential.
func (Credential) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("credential_tenant_joins", Credential_Tenant_Joins.Type),
	}
}

const (
	GeneralModelUnspecified = "unspecified"
	GeneralModelGeneral     = "general"
	GeneralModelCustomer    = "customer"
)

const (
	CredentialTypeModel  = "model"
	CredentialTypePlugin = "plugin"
)
