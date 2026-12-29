package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// ModelCredentialJob identifies a durable Admin API submission.
type ModelCredentialJob struct{ ent.Schema }

func (ModelCredentialJob) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.String("idempotency_key").MaxLen(128).Unique().Immutable(),
		field.String("request_hash").MaxLen(64).Immutable(),
		field.String("operation").MaxLen(24).Immutable(),
		field.String("plugin_id").MaxLen(255).Immutable(),
		field.String("plugin_version").MaxLen(64).Immutable(),
		field.Int("total").Positive().Immutable(),
		field.Time("created_at").Default(schemautil.CurrentUTC).Immutable(),
	}
}
