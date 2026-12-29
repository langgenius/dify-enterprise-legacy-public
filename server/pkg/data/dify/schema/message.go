package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

type Message struct {
	ent.Schema
}

func (Message) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("app_id", uuid.UUID{}),
		field.Int("message_tokens").Default(0),
		field.Int("answer_tokens").Default(0),
		field.Float("provider_response_latency").Default(0),
		field.String("status").MaxLen(255).Default("normal"),
		field.Text("error").Optional().Nillable(),
		field.String("invoke_from").MaxLen(255).Optional().Nillable(),
		field.UUID("from_end_user_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("from_account_id", uuid.UUID{}).Optional().Nillable(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.UUID("workflow_run_id", uuid.UUID{}).Optional().Nillable(),
		field.String("app_mode").MaxLen(255).Optional().Nillable(),
	}
}

func (Message) Edges() []ent.Edge {
	return nil
}

func (Message) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "messages",
			Skip:  true,
		},
	}
}
