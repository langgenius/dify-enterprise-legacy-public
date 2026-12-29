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

type PinnedConversation struct {
	ent.Schema
}

func (PinnedConversation) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("app_id", uuid.UUID{}),
		field.UUID("environment_id", uuid.UUID{}),
		field.UUID("conversation_id", uuid.UUID{}),
		field.String("from_end_user_id").MaxLen(255),
		field.String("from_subject_type").MaxLen(32),
		field.Time("created_at").SchemaType(schemautil.MySQLDateTime6()).Immutable().Default(schemautil.CurrentUTC),
	}
}

func (PinnedConversation) Edges() []ent.Edge {
	return nil
}

func (PinnedConversation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields(
			"tenant_id",
			"app_id",
			"environment_id",
			"conversation_id",
			"from_end_user_id",
			"from_subject_type",
		).Unique(),
		index.Fields(
			"tenant_id",
			"app_id",
			"environment_id",
			"from_end_user_id",
			"from_subject_type",
			"created_at",
		),
		index.Fields("environment_id"),
	}
}

func (PinnedConversation) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "app_deploy_pinned_conversations"},
	}
}
