package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// ResourceGroup holds the schema definition for the ResourceGroup entity.
type ResourceGroup struct {
	ent.Schema
}

// Fields of the ResourceGroup.
func (ResourceGroup) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Default(uuid.New),
		field.String("name").NotEmpty(),
		field.String("description").Default(""),
		field.Bool("enabled").Default(false),
		field.Int64("token_quota").Default(0),
		field.Int32("token_action").Default(2), // 2 = LIMIT_ACTION_TRACK
		field.Int32("rpm_limit").Default(0),
		field.Int32("rpm_action").Default(1), // 1 = LIMIT_ACTION_BLOCK
		field.Int32("concurrency_limit").Default(0),
		field.Int32("concurrency_action").Default(2), // 2 = LIMIT_ACTION_TRACK
		field.Time("rpm_limit_reached_at").Optional().Nillable(),
		field.Time("concurrency_limit_reached_at").Optional().Nillable(),
		field.Time("token_limit_reached_at").Optional().Nillable(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

// Edges of the ResourceGroup.
func (ResourceGroup) Edges() []ent.Edge {
	return nil
}

// Indexes of the ResourceGroup.
func (ResourceGroup) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("name").Unique(),
	}
}

func (ResourceGroup) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "resource_groups",
		},
	}
}
