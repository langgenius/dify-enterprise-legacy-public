package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type UploadFile struct {
	ent.Schema
}

func (UploadFile) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New),
		field.UUID("tenant_id", uuid.UUID{}),
		field.String("created_by_role").MaxLen(255).Default("account"),
		field.UUID("created_by", uuid.UUID{}),
	}
}

func (UploadFile) Edges() []ent.Edge {
	return nil
}

func (UploadFile) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{
			Table: "upload_files",
			Skip:  true,
		},
	}
}
