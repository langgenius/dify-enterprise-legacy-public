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

// EnterpriseAccountFilterStaging stores request-scoped account candidate sets.
type EnterpriseAccountFilterStaging struct {
	ent.Schema
}

func (EnterpriseAccountFilterStaging) Fields() []ent.Field {
	return []ent.Field{
		field.String("request_id").NotEmpty().MaxLen(64),
		field.UUID("account_id", uuid.UUID{}),
		field.String("scope_type").NotEmpty().Default("account_filter_default").MaxLen(32),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("expired_at"),
	}
}

func (EnterpriseAccountFilterStaging) Edges() []ent.Edge {
	return nil
}

func (EnterpriseAccountFilterStaging) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("request_id", "account_id").Unique(),
		index.Fields("expired_at"),
		index.Fields("scope_type", "created_at"),
	}
}

func (EnterpriseAccountFilterStaging) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "enterprise_account_filter_staging",
		},
	}
}
