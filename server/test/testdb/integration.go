package testdb

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	_ "github.com/lib/pq"

	"github.com/langgenius/dify-enterprise/pkg/apis/common"
)

type IntegrationDataSource struct {
	Engine common.DBDriver
	DSN    string
}

func (d IntegrationDataSource) GetDriver() common.DBDriver { return d.Engine }
func (d IntegrationDataSource) GetSource() (string, error) { return d.DSN, nil }

// NewIntegrationDataSource creates a database owned exclusively by this test.
// Admin DSNs must have CREATE/DROP DATABASE privileges. Never use customer DSNs.
func NewIntegrationDataSource(t *testing.T) IntegrationDataSource {
	t.Helper()
	engine := os.Getenv("ENTERPRISE_TEST_DB_ENGINE")
	dsn := os.Getenv("ENTERPRISE_TEST_DB_ADMIN_DSN")
	if strings.TrimSpace(dsn) == "" {
		t.Fatal("ENTERPRISE_TEST_DB_ADMIN_DSN is required; use make test-integration")
	}
	name := "enterprise_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	driver := engine
	source := ""
	var create, drop string
	switch common.DBDriver(engine) {
	case common.EnginePostgres:
		u, err := url.Parse(dsn)
		if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
			t.Fatal("PostgreSQL admin DSN must be a postgres:// or postgresql:// URL")
		}
		u.Path = "/" + name
		source = u.String()
		create = fmt.Sprintf(`CREATE DATABASE "%s"`, name)
		drop = fmt.Sprintf(`DROP DATABASE "%s" WITH (FORCE)`, name)
	case common.EngineMySQL, common.EngineTiDB:
		driver = "mysql"
		cfg, err := mysql.ParseDSN(dsn)
		if err != nil {
			t.Fatal("invalid MySQL admin DSN")
		}
		cfg.DBName = name
		cfg.ParseTime = true
		source = cfg.FormatDSN()
		create = fmt.Sprintf("CREATE DATABASE `%s` CHARACTER SET utf8mb4 COLLATE utf8mb4_bin", name)
		drop = fmt.Sprintf("DROP DATABASE `%s`", name)
	default:
		t.Fatalf("unsupported ENTERPRISE_TEST_DB_ENGINE %q", engine)
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		t.Fatal("open integration admin connection failed")
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if _, err := db.ExecContext(ctx, create); err != nil {
		t.Fatalf("create integration database: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := db.ExecContext(ctx, drop); err != nil {
			t.Errorf("drop integration database: %v", err)
		}
	})
	var version string
	if err := db.QueryRowContext(ctx, "SELECT version()").Scan(&version); err != nil {
		t.Fatalf("read database version: %v", err)
	}
	t.Logf("integration database engine=%s version=%s", engine, version)
	return IntegrationDataSource{Engine: common.DBDriver(engine), DSN: source}
}
