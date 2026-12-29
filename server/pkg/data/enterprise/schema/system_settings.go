package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// SystemSettings holds the schema definition for the SystemSettings entity.
type SystemSettings struct {
	ent.Schema
}

// Fields of the SystemSettings.
func (SystemSettings) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.String("key"),
		field.Text("value"),
		field.UUID("last_updated_by", uuid.UUID{}),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

// Edges of the SystemSettings.
func (SystemSettings) Edges() []ent.Edge {
	return nil
}

func (SystemSettings) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "sys_settings"},
	}
}
