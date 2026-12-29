package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// EnterpriseLicense holds the schema definition for the EnterpriseLicense entity.
type EnterpriseLicense struct {
	ent.Schema
}

// Fields of the EnterpriseLicense.
func (EnterpriseLicense) Fields() []ent.Field {
	incrementalEnabled := false
	return []ent.Field{
		field.Int("id").Unique().Immutable().Annotations(entsql.Annotation{
			Incremental: &incrementalEnabled,
		}),
		field.String("cluster_id").Optional().Nillable().MaxLen(128).Unique(),
		field.String("license").Nillable().MaxLen(1500),
	}
}

// Edges of the EnterpriseLicense.
func (EnterpriseLicense) Edges() []ent.Edge {
	return nil
}

func (EnterpriseLicense) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "licenses",
		},
	}
}
