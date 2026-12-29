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

type Conversation struct {
	ent.Schema
}

func (Conversation) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("app_id", uuid.UUID{}),
		field.UUID("environment_id", uuid.UUID{}),
		field.UUID("deployment_id", uuid.UUID{}).Immutable(),
		field.String("name").MaxLen(255).Default(""),
		field.Text("introduction").Default(""),
		field.JSON("inputs", map[string]any{}),
		field.String("from_end_user_id").MaxLen(255),
		field.String("from_subject_type").MaxLen(32),
		field.Enum("from_channel").Values("web_app", "service_api"),
		field.Int64("dialogue_count").Default(0),
		field.Bool("is_deleted").Default(false),
		field.Time("created_at").SchemaType(schemautil.MySQLDateTime6()).Immutable().Default(schemautil.CurrentUTC),
		field.Time("updated_at").SchemaType(schemautil.MySQLDateTime6()).Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

func (Conversation) Edges() []ent.Edge {
	return nil
}

func (Conversation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "app_id", "environment_id", "from_end_user_id", "updated_at"),
		index.Fields("environment_id"),
	}
}

func (Conversation) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "app_deploy_conversations",
		},
	}
}
