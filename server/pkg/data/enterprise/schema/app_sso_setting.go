package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// AppSSOSetting holds the schema definition for the AppSSOSetting entity.
type AppSSOSetting struct {
	ent.Schema
}

// Fields of the AppSSOSetting.
func (AppSSOSetting) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.UUID("app_id", uuid.UUID{}),
		field.Bool("web_sso_enabled"),
		field.UUID("last_updated_by", uuid.UUID{}),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

// Edges of the AppSSOSetting.
func (AppSSOSetting) Edges() []ent.Edge {
	return nil
}

func (AppSSOSetting) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "app_sso_settings",
		},
	}
}
