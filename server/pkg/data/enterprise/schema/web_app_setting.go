package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// WebAppSetting holds the schema definition for the WebAppSetting entity.
type WebAppSetting struct {
	ent.Schema
}

// Fields of the WebAppSetting.
func (WebAppSetting) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Default(uuid.New),
		field.UUID("app_id", uuid.UUID{}).Unique(),
		field.String("app_code"),
		field.Enum("access_mode").GoType(access.Mode("")),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

// Edges of the WebAppSetting.
func (WebAppSetting) Edges() []ent.Edge {
	return nil
}

func (WebAppSetting) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "web_app_settings",
		},
	}
}
