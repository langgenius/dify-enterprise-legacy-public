package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

type RevisionCredentialRef struct {
	ent.Schema
}

func (RevisionCredentialRef) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.UUID("revision_id", uuid.UUID{}),
		field.String("slot_key").MaxLen(255),
		field.String("provider_id").MaxLen(255),
		field.Enum("category").GoType(appdeploy.PluginCategory("")),
		field.UUID("credential_id", uuid.UUID{}),
		field.Time("created_at").SchemaType(schemautil.MySQLDateTime6()).Immutable().Default(schemautil.CurrentUTC),
	}
}

func (RevisionCredentialRef) Edges() []ent.Edge {
	return nil
}

func (RevisionCredentialRef) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("revision_id", "slot_key").Unique(),
		index.Fields("credential_id"),
	}
}

func (RevisionCredentialRef) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "app_deploy_revision_credential_refs",
		},
	}
}
