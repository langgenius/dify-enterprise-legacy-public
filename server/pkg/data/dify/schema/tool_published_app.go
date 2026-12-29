package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// ToolPublishedApp holds the schema definition for the ToolPublishedApp entity.
// Source: /Users/gareth/Documents/Code/dify/api/models/tools.py:498
// Table: tool_published_apps
// Note: Deprecated - Legacy feature for apps published as tools
type ToolPublishedApp struct {
	ent.Schema
}

func (ToolPublishedApp) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("app_id", uuid.UUID{}),
		field.UUID("user_id", uuid.UUID{}),
	}
}

func (ToolPublishedApp) Edges() []ent.Edge {
	return nil
}

func (ToolPublishedApp) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "tool_published_apps",
			Skip:  true,
		},
	}
}
