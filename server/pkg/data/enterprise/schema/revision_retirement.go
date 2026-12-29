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

type RevisionRetirement struct {
	ent.Schema
}

func (RevisionRetirement) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.UUID("deployment_id", uuid.UUID{}),
		field.UUID("revision_id", uuid.UUID{}),
		field.Int64("assignment_generation").StorageKey("generation"),
		field.Enum("state").GoType(appdeploy.RevisionRetirementState("")),
		field.Time("force_prune_at").SchemaType(schemautil.MySQLDateTime6()),
		field.Time("pruned_at").SchemaType(schemautil.MySQLDateTime6()).Optional().Nillable(),
		field.Time("created_at").SchemaType(schemautil.MySQLDateTime6()).Immutable().Default(schemautil.CurrentUTC),
		field.Time("updated_at").SchemaType(schemautil.MySQLDateTime6()).Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

func (RevisionRetirement) Edges() []ent.Edge {
	return nil
}

func (RevisionRetirement) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("deployment_id", "revision_id", "assignment_generation").Unique(),
		index.Fields("deployment_id", "state"),
		index.Fields("state", "force_prune_at"),
	}
}

func (RevisionRetirement) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "app_deploy_revision_retirements",
		},
	}
}
