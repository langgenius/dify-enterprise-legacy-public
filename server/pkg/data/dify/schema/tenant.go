package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

type Tenant struct {
	ent.Schema
}

func (Tenant) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.String("name"),
		field.Text("encrypt_public_key"),
		field.String("plan").Default("basic").NotEmpty(),
		field.String("status").Default("normal").NotEmpty(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC),
		field.Text("custom_config"),
	}
}

func (Tenant) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("tenant_account_joins", TenantAccountJoin.Type),
	}
}

func (Tenant) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "tenants",
		},
	}
}

type TenantAccountJoin struct {
	ent.Schema
}

func (TenantAccountJoin) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("account_id", uuid.UUID{}),
		field.String("role").Default("normal").NotEmpty(),
		field.UUID("invited_by", uuid.UUID{}),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC),
		field.Bool("current").Default(false),
	}
}

func (TenantAccountJoin) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("tenant", Tenant.Type).
			Required().
			Ref("tenant_account_joins").
			Field("tenant_id").
			Unique(),
		edge.From("account", DifyAccount.Type).
			Required().
			Ref("tenant_account_joins").
			Field("account_id").
			Unique(),
	}
}

func (TenantAccountJoin) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "tenant_account_joins",
		},
	}
}
