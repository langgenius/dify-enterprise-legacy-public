package data

import (
	"context"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	_ "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	audit_ent "github.com/langgenius/dify-enterprise/pkg/data/audit/ent"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprisebootstrap "github.com/langgenius/dify-enterprise/pkg/data/enterprise/bootstrap"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	plugin_ent "github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	db "github.com/langgenius/dify-enterprise/pkg/observability/db"
)

/**
This is the data layer for the entire project. The structure of the data layer aligns with the physical organization of databases.
There are currently three databases:
- enterprise database: by enterprise services
- plugin database: by plugin daemon
- dify database: by dify

TODO: migrate all data entities to this package.
*/

type EnterpriseClient *ent.Client
type PluginClient *plugin_ent.Client
type DifyClient *dify_ent.Client

type AuditClient *audit_ent.Client

func NewEnterpriseClientWithMigrateForTest(cfg common.DataSource) (EnterpriseClient, error) {
	client, err := NewEnterpriseClient(cfg)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	if err = client.Schema.Create(ctx); err != nil {
		return nil, err
	}
	if err = enterprisebootstrap.Ensure(ctx, client); err != nil {
		return nil, err
	}
	return client, nil
}

func NewDifyClientWithMigrateForTest(cfg common.DataSource) (DifyClient, error) {
	client, err := NewDifyClient(cfg)
	if err != nil {
		return nil, err
	}
	if err = client.Schema.Create(context.Background()); err != nil {
		return nil, err
	}
	return client, nil
}
func NewEnterpriseClient(cfg common.DataSource) (EnterpriseClient, error) {
	source, err := cfg.GetSource()
	if err != nil {
		return nil, err
	}
	driverName := normalizeDriver(cfg.GetDriver())
	drv, err := db.OpenInstrumented(driverName, source,
		db.DefaultConfig(driverName, "enterprise"),
	)
	if err != nil {
		return nil, err
	}
	return ent.NewClient(ent.Driver(drv)), nil
}

func NewAuditClient(cfg common.DataSource) (AuditClient, error) {
	source, err := cfg.GetSource()
	if err != nil {
		return nil, err
	}
	driverName := normalizeDriver(cfg.GetDriver())
	drv, err := db.OpenInstrumented(driverName, source,
		db.DefaultConfig(driverName, "audit"),
	)
	if err != nil {
		return nil, err
	}
	return audit_ent.NewClient(audit_ent.Driver(drv)), nil
}

func NewPluginClient(cfg common.DataSource) (PluginClient, error) {
	source, err := cfg.GetSource()
	if err != nil {
		return nil, err
	}
	driverName := normalizeDriver(cfg.GetDriver())
	drv, err := db.OpenInstrumented(driverName, source,
		db.DefaultConfig(driverName, "plugin"),
	)
	if err != nil {
		return nil, err
	}
	return plugin_ent.NewClient(plugin_ent.Driver(drv)), nil
}

func NewDifyClient(cfg common.DataSource) (DifyClient, error) {
	source, err := cfg.GetSource()
	if err != nil {
		return nil, err
	}
	driverName := normalizeDriver(cfg.GetDriver())
	drv, err := db.OpenInstrumented(driverName, source,
		db.DefaultConfig(driverName, "dify"),
	)
	if err != nil {
		return nil, err
	}
	return dify_ent.NewClient(dify_ent.Driver(drv)), nil
}

func normalizeDriver(driver common.DBDriver) string {
	if driver == common.EngineTiDB {
		return string(common.EngineMySQL)
	}
	return string(driver)
}

// UUIDFieldInArray creates a predicate for "field = ANY(array)" using PostgreSQL array parameter.
// This avoids the 65535 parameter limit by passing the entire array as a single parameter.
func UUIDFieldInArray(field string, values []uuid.UUID) func(*sql.Selector) {
	return func(s *sql.Selector) {
		if len(values) == 0 {
			// IN empty set => always false
			s.Where(sql.P(func(b *sql.Builder) { b.WriteString("FALSE") }))
			return
		}

		if s.Dialect() == dialect.Postgres {
			s.Where(sql.P(func(b *sql.Builder) {
				b.Ident(s.C(field)).WriteString(" = ANY(").Arg(pq.Array(values)).WriteByte(')')
			}))
			return
		}
		s.Where(inValuesPredicate(s, field, values, false))
	}
}

// UUIDFieldNotInArray creates a predicate for "field <> ALL(array)" using PostgreSQL array parameter.
// This is equivalent to "field NOT IN (...)" but avoids the 65535 parameter limit.
func UUIDFieldNotInArray(field string, values []uuid.UUID) func(*sql.Selector) {
	return func(s *sql.Selector) {
		if len(values) == 0 {
			// NOT IN empty set => always true (no filtering needed)
			return
		}

		if s.Dialect() == dialect.Postgres {
			s.Where(sql.P(func(b *sql.Builder) {
				b.Ident(s.C(field)).WriteString(" <> ALL(").Arg(pq.Array(values)).WriteByte(')')
			}))
			return
		}
		s.Where(inValuesPredicate(s, field, values, true))
	}
}

func inValuesPredicate(s *sql.Selector, field string, values []uuid.UUID, negated bool) *sql.Predicate {
	return sql.P(func(b *sql.Builder) {
		b.Ident(s.C(field))
		if negated {
			b.WriteString(" NOT IN (")
		} else {
			b.WriteString(" IN (")
		}
		for i, v := range values {
			if i > 0 {
				b.WriteString(", ")
			}
			b.Arg(v)
		}
		b.WriteByte(')')
	})
}
