// Package schemautil provides common utility functions for Ent schemas.
package schemautil

import (
	"time"

	"entgo.io/ent/dialect"
)

// CurrentUTC returns the current time in UTC.
// This function is designed to be used as a default value generator
// for Ent schema time fields (e.g., created_at, updated_at).
//
// Usage:
//
//	field.Time("created_at").Default(schemautil.CurrentUTC)
//	field.Time("updated_at").Default(schemautil.CurrentUTC).UpdateDefault(schemautil.CurrentUTC)
func CurrentUTC() time.Time {
	return time.Now().UTC()
}

// MySQLDateTime6 overrides ent's MySQL/TiDB default for time columns
// (second-precision, 2038-bounded `timestamp`) with microsecond datetime.
// Postgres and SQLite ignore the override. Cursor columns depend on
// sub-second precision surviving a DB round-trip.
func MySQLDateTime6() map[string]string {
	return map[string]string{dialect.MySQL: "datetime(6)"}
}
