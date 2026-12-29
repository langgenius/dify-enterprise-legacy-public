package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

type Dataset struct {
	ent.Schema
}

func (Dataset) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.String("name").MaxLen(255),
		field.Text("description").Optional(),
		field.String("provider").Default("vendor"),
		field.String("permission").Default("only_me"),
		field.String("data_source_type").Optional(),
		field.String("indexing_technique").Optional(),
		field.Text("index_struct").Optional(),
		field.UUID("created_by", uuid.UUID{}),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.UUID("updated_by", uuid.UUID{}).Optional(),
		field.Time("updated_at").Default(schemautil.CurrentUTC),
		field.String("embedding_model").Optional(),
		field.String("embedding_model_provider").Optional(),
		field.UUID("collection_binding_id", uuid.UUID{}).Optional(),
		field.JSON("retrieval_model", map[string]any{}).Optional(),
		field.Bool("built_in_field_enabled").Default(false),
		field.UUID("pipeline_id", uuid.UUID{}).Optional(),
	}
}

func (Dataset) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("pipeline", Pipeline.Type).Ref("datasets").Unique().Field("pipeline_id"),
	}
}

func (Dataset) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "datasets"},
	}
}
