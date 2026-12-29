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

type ChatMessage struct {
	ent.Schema
}

func (ChatMessage) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.UUID("conversation_id", uuid.UUID{}),
		field.UUID("parent_message_id", uuid.UUID{}).Optional().Nillable(),
		field.Int64("dialogue_count").Default(1),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("app_id", uuid.UUID{}),
		field.UUID("environment_id", uuid.UUID{}),
		field.Text("query").Default(""),
		field.JSON("inputs", map[string]any{}),
		field.Text("answer").Default(""),
		field.Enum("status").Values("created", "normal", "stopped", "error").Default("created"),
		field.Text("error").Optional().Nillable(),
		field.Int64("total_tokens").Default(0),
		field.JSON("usage", map[string]any{}).Optional(),
		field.JSON("message_metadata", map[string]any{}).Optional(),
		field.JSON("files", []ChatMessageFile{}).Optional(),
		field.String("task_id").MaxLen(255).NotEmpty(),
		field.Time("created_at").SchemaType(schemautil.MySQLDateTime6()).Immutable().Default(schemautil.CurrentUTC),
		field.Time("updated_at").SchemaType(schemautil.MySQLDateTime6()).Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

func (ChatMessage) Edges() []ent.Edge {
	return nil
}

func (ChatMessage) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("conversation_id", "created_at", "id"),
		index.Fields("tenant_id", "created_at"),
		index.Fields("environment_id"),
		// A task id opens exactly one turn: the pair is what makes a retried
		// BeginRun join the turn it already opened instead of counting a second.
		index.Fields("environment_id", "task_id").Unique(),
	}
}

func (ChatMessage) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "app_deploy_chat_messages",
		},
	}
}

// ChatMessageFile is the persisted shape of the files column: a signed URL is
// never stored, only enough to re-mint one on demand.
type ChatMessageFile struct {
	FileID    uuid.UUID `json:"file_id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	MIMEType  string    `json:"mime_type"`
	Extension string    `json:"extension"`
	BelongsTo string    `json:"belongs_to"`
}
