package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type ProviderOrder struct {
	ent.Schema
}

func (ProviderOrder) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("account_id", uuid.UUID{}),
	}
}

func (ProviderOrder) Edges() []ent.Edge {
	return nil
}

func (ProviderOrder) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "provider_orders",
			Skip:  true,
		},
	}
}
