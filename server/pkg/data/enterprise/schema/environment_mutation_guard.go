package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

type EnvironmentMutationGuard struct {
	ent.Schema
}

func (EnvironmentMutationGuard) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").Unique().Immutable(),
	}
}

func (EnvironmentMutationGuard) Edges() []ent.Edge {
	return nil
}

func (EnvironmentMutationGuard) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "app_deploy_environment_mutation_guards"},
	}
}
