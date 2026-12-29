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

type ConversationVariable struct {
	ent.Schema
}

func (ConversationVariable) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.UUID("conversation_id", uuid.UUID{}),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("app_id", uuid.UUID{}),
		field.UUID("environment_id", uuid.UUID{}),
		field.String("name").MaxLen(255).SchemaType(schemautil.MySQLCaseSensitiveVarchar(255)),
		field.String("value_type").MaxLen(64),
		field.Text("data"),
		field.Text("description").Optional().Nillable(),
		field.Time("created_at").SchemaType(schemautil.MySQLDateTime6()).Immutable().Default(schemautil.CurrentUTC),
		field.Time("updated_at").SchemaType(schemautil.MySQLDateTime6()).Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

func (ConversationVariable) Edges() []ent.Edge {
	return nil
}

func (ConversationVariable) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("conversation_id", "name").Unique(),
		index.Fields("environment_id", "app_id"),
		index.Fields("tenant_id", "app_id"),
	}
}

func (ConversationVariable) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "app_deploy_conversation_variables",
		},
	}
}
