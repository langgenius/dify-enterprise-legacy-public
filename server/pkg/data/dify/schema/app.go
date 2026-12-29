package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

type DifyApp struct {
	ent.Schema
}

func (DifyApp) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.String("name").MaxLen(255),
		field.Text("description").Default(""),
		field.String("mode"),
		field.String("icon_type").Optional().MaxLen(255),
		field.String("icon").Optional().MaxLen(255),
		field.String("icon_background").Optional().MaxLen(255),
		field.UUID("app_model_config_id", uuid.UUID{}).Optional(),
		field.UUID("workflow_id", uuid.UUID{}).Optional(),
		field.String("status").Default("normal"),
		field.Bool("enable_site").Default(false),
		field.Bool("enable_api").Default(false),
		field.Int("api_rpm").Default(0),
		field.Int("api_rph").Default(0),
		field.Bool("is_demo").Default(false),
		field.Bool("is_public").Default(false),
		field.Bool("is_universal").Default(false),
		field.Text("tracing").Optional(),
		field.Int("max_active_requests").Optional(),
		field.UUID("created_by", uuid.UUID{}).Optional(),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.UUID("updated_by", uuid.UUID{}).Optional(),
		field.Time("updated_at").Default(schemautil.CurrentUTC),
		field.Bool("use_icon_as_answer_icon").Default(false),
	}
}

func (DifyApp) Edges() []ent.Edge {
	return nil
}

func (DifyApp) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "apps",
			Skip:  true,
		},
	}
}

type DifyAppModelConfig struct {
	ent.Schema
}

func (DifyAppModelConfig) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Unique(),
		field.String("app_id").NotEmpty(),
		field.String("provider").NotEmpty(),
		field.String("model").NotEmpty(),
		field.String("configs").NotEmpty(),
		field.String("agent_mode").NotEmpty(),
		field.String("created_by").Optional(),
		field.Time("created_at"),
		field.String("updated_by").Optional(),
		field.Time("updated_at"),
	}
}

func (DifyAppModelConfig) Edges() []ent.Edge {
	return nil
}

func (DifyAppModelConfig) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "app_model_configs",
			Skip:  true,
		},
	}
}
