package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// SelectorRules is for SaaS
type SelectorRules struct {
	ent.Schema
}

func (SelectorRules) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.String("name"),
		field.String("keyword"),
		field.String("runner"),
		field.String("builder"),
		field.String("load").Default("normal"),
	}
}

func (SelectorRules) Edges() []ent.Edge {
	return nil
}

func (SelectorRules) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "selector_rules"},
	}
}
