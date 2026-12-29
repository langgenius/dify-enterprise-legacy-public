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

type Bucket struct {
	ent.Schema
}

func (Bucket) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.String("name").MaxLen(63),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
	}
}

func (Bucket) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "enterprise_buckets"},
	}
}

func (Bucket) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("name").Unique(),
	}
}

type Object struct {
	ent.Schema
}

func (Object) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.UUID("bucket_id", uuid.UUID{}),
		field.String("key"),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC),
		field.Int64("content_length"),
		field.String("sha256"),
		field.String("crc32"),
		field.UUID("content_id", uuid.UUID{}).Default(uuid.New),
	}
}

func (Object) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "enterprise_objects"},
	}
}

func (Object) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("bucket_id", "key").Unique(),
	}
}

type ObjectContent struct {
	ent.Schema
}

func (ObjectContent) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.UUID("object_id", uuid.UUID{}),
		field.Bytes("content").MaxLen(1024 * 1024 * 64),
		field.Time("created_at").Default(schemautil.CurrentUTC),
		// TODO: add logic version and checksum if multi versioning is required in the future.
	}
}

func (ObjectContent) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "enterprise_object_contents"},
	}
}

func (ObjectContent) Indexes() []ent.Index {
	return []ent.Index{}
}
