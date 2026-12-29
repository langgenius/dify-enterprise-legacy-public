package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// ModelCredentialJobItem retains each submission's result and encrypted input
// until processing is terminal. The operation ID ties a retry to its write.
type ModelCredentialJobItem struct{ ent.Schema }

func (ModelCredentialJobItem) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("job_id", uuid.UUID{}).Immutable(),
		field.UUID("operation_id", uuid.UUID{}).Immutable(),
		field.UUID("workspace_id", uuid.UUID{}).Immutable(),
		field.Int("ordinal").Positive().Immutable(),
		field.String("item_ref").MaxLen(128).Immutable(),
		field.String("payload_hash").MaxLen(64).Immutable(),
		field.Text("encrypted_input").Optional().Sensitive(),
		field.String("status").MaxLen(16).Default("queued"),
		field.String("stage").MaxLen(24).Default("validate"),
		field.String("credential_id").MaxLen(36).Optional(),
		field.String("revision").MaxLen(48).Optional(),
		field.String("error_code").MaxLen(64).Optional(),
		field.Bool("retryable").Default(false),
		field.Int("attempts").Default(0),
		field.Time("next_run").Default(schemautil.CurrentUTC),
		field.String("lease_token").MaxLen(36).Optional(),
		field.Time("lease_until").Optional(),
	}
}

func (ModelCredentialJobItem) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("job_id", "ordinal").Unique(),
		index.Fields("status", "next_run"),
		index.Fields("status", "lease_until"),
	}
}
