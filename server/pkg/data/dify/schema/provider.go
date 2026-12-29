package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

type ProviderModel struct {
	ent.Schema
}

func (ProviderModel) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.String("tenant_id"),
		field.String("provider_name"),
		field.String("model_name"),
		field.String("model_type"),
		field.Bool("is_valid").Default(true),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC),
		field.String("credential_id"),
	}
}

func (ProviderModel) Edges() []ent.Edge {
	return nil
}

func (ProviderModel) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "provider_models",
			Skip:  true,
		},
	}
}

type ProviderModelCredential struct {
	ent.Schema
}

func (ProviderModelCredential) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.String("tenant_id"),
		field.String("provider_name"),
		field.String("model_name"),
		field.String("model_type"),
		field.String("credential_name"),
		field.Text("encrypted_config"),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC),
	}
}

func (ProviderModelCredential) Edges() []ent.Edge {
	return nil
}

func (ProviderModelCredential) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "provider_model_credentials",
			Skip:  true,
		},
	}
}

type Provider struct {
	ent.Schema
}

func (Provider) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.String("tenant_id"),
		field.String("provider_name"),
		field.String("provider_type"),
		field.Bool("is_valid").Default(true),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC),
		field.UUID("credential_id", uuid.UUID{}).Optional().Nillable(),
	}
}

func (Provider) Edges() []ent.Edge {
	return nil
}

func (Provider) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "providers",
			Skip:  true,
		},
	}
}

type LoadBalancingModelConfig struct {
	ent.Schema
}

func (LoadBalancingModelConfig) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.String("tenant_id"),
		field.String("provider_name"),
		field.String("model_type"),
		field.String("model_name"),
		field.String("name"),
		field.Text("encrypted_config"),
		field.Bool("enabled").Default(true),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC),
		field.UUID("credential_id", uuid.UUID{}).Optional().Nillable(),
		field.String("credential_source_type"),
	}
}

func (LoadBalancingModelConfig) Edges() []ent.Edge {
	return nil
}

func (LoadBalancingModelConfig) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "load_balancing_model_configs",
			Skip:  true,
		},
	}
}
