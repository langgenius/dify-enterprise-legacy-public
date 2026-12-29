package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// dify site
type DifySite struct {
	ent.Schema
}

func (DifySite) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("app_id", uuid.UUID{}),
		field.String("title").MaxLen(255),
		field.String("icon_type").Optional().MaxLen(255),
		field.String("icon").Optional().MaxLen(255),
		field.String("icon_background").Optional().MaxLen(255),
		field.Text("description").Optional(),
		field.String("default_language").MaxLen(255),
		field.String("chat_color_theme").Optional().MaxLen(255),
		field.Bool("chat_color_theme_inverted").Default(false),
		field.String("copyright").Optional().MaxLen(255),
		field.String("privacy_policy").Optional().MaxLen(255),
		field.Bool("show_workflow_steps").Default(true),
		field.Bool("use_icon_as_answer_icon").Default(false),
		field.Text("custom_disclaimer").Default(""),
		field.String("customize_domain").Optional().MaxLen(255),
		field.String("customize_token_strategy"),
		field.Bool("prompt_public").Default(false),
		field.String("status").Default("normal"),
		field.UUID("created_by", uuid.UUID{}).Optional(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.UUID("updated_by", uuid.UUID{}).Optional(),
		field.Time("updated_at").Default(schemautil.CurrentUTC),
		field.String("code").Optional().MaxLen(255),
	}
}

func (DifySite) Edges() []ent.Edge {
	return nil
}

func (DifySite) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "sites",
			Skip:  true,
		},
	}
}
