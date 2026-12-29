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

type DifyAccount struct {
	ent.Schema
}

func (DifyAccount) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.String("email"),
		field.String("normalized_email").Optional().Nillable(),
		field.String("name"),
		field.String("password"),
		field.String("password_salt"),
		field.String("avatar").Nillable().Optional(),
		field.String("interface_language"),
		field.String("interface_theme"),
		field.String("timezone"),
		field.Time("last_login_at").Optional(),
		field.String("last_login_ip").Optional(),
		field.Time("initialized_at"),
		field.String("status").Default("active").NotEmpty(),
		field.Time("created_at"),
		field.Time("updated_at"),
		field.Time("last_active_at"),
	}
}

func (DifyAccount) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("tenant_account_joins", TenantAccountJoin.Type),
	}
}

func (DifyAccount) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "accounts",
		},
	}
}

type DifyAccountIntegrates struct {
	ent.Schema
}

func (DifyAccountIntegrates) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique(),
		field.UUID("account_id", uuid.UUID{}),
		field.String("provider"),
		field.String("open_id"),
		field.String("encrypted_token"),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC),
	}
}

func (DifyAccountIntegrates) Edges() []ent.Edge {
	return nil
}

func (DifyAccountIntegrates) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "account_integrates",
		},
	}
}
