package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// DifyOAuthAccessToken mirrors the Alembic-owned dify.oauth_access_tokens
// table (revision d4a5e1f3c9b7). dify/api owns the migration; ent only
// generates query bindings against it via Skip:true.
type DifyOAuthAccessToken struct {
	ent.Schema
}

func (DifyOAuthAccessToken) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.String("subject_email"),
		field.String("subject_issuer").Optional().Nillable(),
		field.UUID("account_id", uuid.UUID{}).Optional().Nillable(),
		field.String("client_id").MaxLen(64),
		field.String("device_label"),
		field.String("prefix").MaxLen(8),
		field.String("token_hash").MaxLen(64).Optional().Nillable(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("last_used_at").Optional().Nillable(),
		field.Time("expires_at"),
		field.Time("revoked_at").Optional().Nillable(),
	}
}

func (DifyOAuthAccessToken) Edges() []ent.Edge { return nil }

func (DifyOAuthAccessToken) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "oauth_access_tokens",
			Skip:  true,
		},
	}
}
