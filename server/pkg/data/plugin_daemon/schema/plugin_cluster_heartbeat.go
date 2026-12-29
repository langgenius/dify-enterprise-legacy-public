package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

// PluginClusterHeartbeat tracks cluster liveness and reconciler lease.
type PluginClusterHeartbeat struct {
	ent.Schema
}

func (PluginClusterHeartbeat) Fields() []ent.Field {
	epoch := time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)
	return []ent.Field{
		field.String("id").
			StorageKey("cluster_id").
			MaxLen(128).
			Unique().
			Immutable(),
		field.Time("last_seen_at").
			Default(schemautil.CurrentUTC).
			UpdateDefault(schemautil.CurrentUTC),
		field.String("lease_holder").
			MaxLen(255).
			Default(""),
		field.Time("lease_until").
			Default(func() time.Time { return epoch }),
		field.String("state").
			MaxLen(32).
			Default("active"),
		field.Time("bootstrapped_at").
			Optional().
			Nillable(),
		field.Uint32("backfill_crc").
			Default(0),
	}
}

func (PluginClusterHeartbeat) Edges() []ent.Edge {
	return nil
}

func (PluginClusterHeartbeat) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		entsql.Annotation{Table: "plugin_cluster_heartbeat"},
	}
}
