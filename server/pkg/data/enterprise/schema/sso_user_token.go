package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// SSOUserToken holds the schema definition for the SSOUserToken entity.
// Stores IdP refresh tokens (OIDC or OAuth2, both via offline_access) for
// downstream identity forwarding such as MCP per-user token issuance.
//
// SSO is platform-global today (one IdP per deployment); rows are keyed by
// user_id alone. If multi-IdP support is added later, the right shape is a
// separate table rather than a multi-column unique key here.
type SSOUserToken struct {
	ent.Schema
}

// Fields of the SSOUserToken.
func (SSOUserToken) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.UUID("user_id", uuid.UUID{}),
		field.Text("encrypted_refresh_token").NotEmpty(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

// Edges of the SSOUserToken.
func (SSOUserToken) Edges() []ent.Edge {
	return nil
}

// Indexes of the SSOUserToken.
func (SSOUserToken) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id").Unique(),
	}
}
