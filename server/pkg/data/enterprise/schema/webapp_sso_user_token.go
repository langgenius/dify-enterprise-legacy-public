package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// WebAppSSOUserToken stores IdP refresh tokens for PUBLISHED-WEBAPP end-users
// (internal workspace members and external SSO users), used to mint forwarded
// MCP identity tokens. Distinct from SSOUserToken (which is console/dashboard
// Account-keyed): webapp end-users are EndUser rows, so this table is keyed by
// (tenant_id, app_id, end_user_id) — exactly the tuple dify-api forwards.
//
// idp_ref records which IdP to refresh against: "workspace" (internal webapp
// SSO uses the workspace IdP) or "web" (external webapp SSO uses the WebSettings
// IdP). subject (email) and account_id are recorded for audit; account_id is
// null for external users (no dify Account exists).
type WebAppSSOUserToken struct {
	ent.Schema
}

func (WebAppSSOUserToken) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("app_id", uuid.UUID{}),
		field.UUID("end_user_id", uuid.UUID{}),
		field.String("idp_ref").NotEmpty(),                          // "workspace" | "web"
		field.String("subject").Optional(),                          // IdP subject / email, audit only
		field.UUID("account_id", uuid.UUID{}).Optional().Nillable(), // internal only
		field.Text("encrypted_refresh_token").NotEmpty(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

func (WebAppSSOUserToken) Edges() []ent.Edge {
	return nil
}

func (WebAppSSOUserToken) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tenant_id", "app_id", "end_user_id").Unique(),
	}
}
