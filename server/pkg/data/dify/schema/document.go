package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// dify document
type DifyDocument struct {
	ent.Schema
}

func (DifyDocument) Fields() []ent.Field {
	return []ent.Field{
		// Initial fields
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.UUID("dataset_id", uuid.UUID{}),
		field.Int("position"),
		field.String("data_source_type"),
		field.Text("data_source_info").Optional(),
		field.UUID("dataset_process_rule_id", uuid.UUID{}).Optional(),
		field.String("batch"),
		field.String("name").MaxLen(255),
		field.String("created_from"),
		field.UUID("created_by", uuid.UUID{}),
		field.UUID("created_api_request_id", uuid.UUID{}).Optional(),
		field.Time("created_at").Default(schemautil.CurrentUTC),

		// Processing fields
		field.Time("processing_started_at").Optional(),

		// Parsing fields
		field.Text("file_id").Optional(),
		field.Int("word_count").Optional(),
		field.Time("parsing_completed_at").Optional(),

		// Cleaning fields
		field.Time("cleaning_completed_at").Optional(),

		// Splitting fields
		field.Time("splitting_completed_at").Optional(),

		// Indexing fields
		field.Int("tokens").Optional(),
		field.Float("indexing_latency").Optional(),
		field.Time("completed_at").Optional(),

		// Pause fields
		field.Bool("is_paused").Default(false).Optional(),
		field.UUID("paused_by", uuid.UUID{}).Optional(),
		field.Time("paused_at").Optional(),

		// Error fields
		field.Text("error").Optional(),
		field.Time("stopped_at").Optional(),

		// Basic fields
		field.String("indexing_status").Default("waiting"),
		field.Bool("enabled").Default(true),
		field.Time("disabled_at").Optional(),
		field.UUID("disabled_by", uuid.UUID{}).Optional(),
		field.Bool("archived").Default(false),
		field.String("archived_reason").Optional(),
		field.UUID("archived_by", uuid.UUID{}).Optional(),
		field.Time("archived_at").Optional(),
		field.Time("updated_at").Default(schemautil.CurrentUTC),
		field.String("doc_type").Optional().MaxLen(40),
		field.JSON("doc_metadata", map[string]any{}).Optional(),
		field.String("doc_form").Default("text_model"),
		field.String("doc_language").Optional(),
	}
}

func (DifyDocument) Edges() []ent.Edge {
	return nil
}

func (DifyDocument) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "documents",
			Skip:  true,
		},
	}
}
