package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// Credential_Tenant_Joins holds the schema definition for the Credential_Tenant_Joins entity.
type Credential_Tenant_Joins struct {
	ent.Schema
}

// Fields of the Credential_Tenant_Joins.
func (Credential_Tenant_Joins) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.String("display_name").MaxLen(255),
		field.UUID("credential_id", uuid.UUID{}),
		field.String("allocated_tenant").NotEmpty(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
		field.String("dify_credential_id").Optional(),
	}
}

// Edges of the Credential_Tenant_Joins.
func (Credential_Tenant_Joins) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("credential", Credential.Type).
			Ref("credential_tenant_joins").
			Unique().Required().
			Field("credential_id"),
	}
}

func (Credential_Tenant_Joins) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("allocated_tenant"),
		index.Fields("credential_id"),
	}
}
