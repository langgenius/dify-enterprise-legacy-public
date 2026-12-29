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

// Environment is an AppRunner deployment target.
type Environment struct {
	ent.Schema
}

func (Environment) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Unique().Immutable().Default(uuid.New),
		field.String("name").MaxLen(255).SchemaType(schemautil.MySQLCaseSensitiveVarchar(255)),
		field.Text("description").Optional(),
		field.Enum("mode").GoType(appdeploy.EnvironmentMode("")),
		field.Enum("backend").GoType(appdeploy.EnvironmentBackend("")),
		field.String("namespace").MaxLen(253).Optional(),
		// cpu_pool is what this environment may spend on app-runners. A shared
		// environment spends it all on its one runner; an isolated environment
		// hands it out to deployments, which is the second level of the CPU quota.
		field.Int64("cpu_pool").GoType(appdeploy.MilliCPU(0)).Default(int64(appdeploy.MilliCPUPerCore)).Positive(),
		// max_memory_mib is the ceiling for the runner this environment owns.
		// Unset leaves that runner sized from cpu_pool; which modes may set it is
		// biz.validateEnvironmentMemory's to say.
		field.Int64("max_memory_mib").Optional().Nillable().Positive(),
		field.Enum("status").GoType(appdeploy.EnvironmentStatus("")),
		field.Text("status_message").Optional(),
		field.JSON("last_error", &EnvironmentLastError{}).Optional(),
		field.Int64("assignment_revision").Default(1).Positive(),
		field.Int("version").Default(1),
		field.UUID("created_by", uuid.UUID{}),
		field.Time("created_at").SchemaType(schemautil.MySQLDateTime6()).Immutable().Default(schemautil.CurrentUTC),
		field.Time("updated_at").SchemaType(schemautil.MySQLDateTime6()).Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

func (Environment) Edges() []ent.Edge {
	return nil
}

func (Environment) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("name").Unique(),
		index.Fields("status", "updated_at"),
	}
}

func (Environment) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "app_deploy_environments",
		},
	}
}

type EnvironmentLastError struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}
