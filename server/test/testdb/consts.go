package testdb

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
	_ "github.com/mattn/go-sqlite3"

	"github.com/langgenius/dify-enterprise/pkg/apis/common"
)

const (
	EnvDriver = "TEST_DB_DRIVER"
	EnvDSN    = "TEST_DB_DSN"

	defaultSQLiteSource = "file::memory:?cache=shared&_fk=1"
	sqliteDriver        = "sqlite3"
)

// Driver returns the active test database driver configured via TEST_DB_DRIVER.
// Defaults to sqlite3 when unset.
func Driver() common.DBDriver {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvDriver))) {
	case "", sqliteDriver, "sqlite":
		return common.DBDriver(sqliteDriver)
	case "postgres", "postgresql", "pg":
		return common.EnginePostgres
	case "mysql", "tidb":
		return common.EngineMySQL
	default:
		return common.DBDriver(strings.TrimSpace(os.Getenv(EnvDriver)))
	}
}

// TestDataSource implements common.DataSource for tests.
// By default it uses in-memory SQLite. When TEST_DB_DRIVER is set to "postgres"
// or "mysql" (with TEST_DB_DSN), each TestDataSource lazily provisions an
// isolated schema (Postgres) or database (MySQL) on first GetSource() call.
type TestDataSource struct {
	driver  common.DBDriver
	baseDSN string
	unique  bool

	once     sync.Once
	source   string
	schema   string
	adminDSN string
	initErr  error
}

func (t *TestDataSource) GetDriver() common.DBDriver {
	if t.driver == "" {
		return common.DBDriver(sqliteDriver)
	}
	return t.driver
}

func (t *TestDataSource) GetSource() (string, error) {
	t.once.Do(func() {
		t.init()
	})
	return t.source, t.initErr
}

func (t *TestDataSource) init() {
	switch t.GetDriver() {
	case common.DBDriver(sqliteDriver):
		if t.source != "" {
			return
		}
		if t.unique {
			t.source = fmt.Sprintf("file:test-%s?mode=memory&cache=shared&_fk=1", uuid.New().String())
			return
		}
		t.source = defaultSQLiteSource

	case common.EnginePostgres:
		baseDSN := strings.TrimSpace(t.baseDSN)
		if baseDSN == "" {
			t.initErr = fmt.Errorf("testdb: %s is required when %s=postgres", EnvDSN, EnvDriver)
			return
		}
		schema := newTestNamespace()
		if err := execAdminDDL(string(common.EnginePostgres), baseDSN, fmt.Sprintf(`CREATE SCHEMA "%s"`, schema)); err != nil {
			t.initErr = fmt.Errorf("testdb: create postgres schema %q: %w", schema, err)
			return
		}
		src, err := withPostgresSearchPath(baseDSN, schema)
		if err != nil {
			t.initErr = fmt.Errorf("testdb: build postgres DSN: %w", err)
			return
		}
		t.schema = schema
		t.adminDSN = baseDSN
		t.source = src

	case common.EngineMySQL:
		baseDSN := strings.TrimSpace(t.baseDSN)
		if baseDSN == "" {
			t.initErr = fmt.Errorf("testdb: %s is required when %s=mysql", EnvDSN, EnvDriver)
			return
		}
		cfg, err := mysql.ParseDSN(baseDSN)
		if err != nil {
			t.initErr = fmt.Errorf("testdb: parse mysql DSN: %w", err)
			return
		}
		adminCfg := *cfg
		adminCfg.DBName = ""
		adminDSN := adminCfg.FormatDSN()

		dbName := newTestNamespace()
		if err := execAdminDDL(string(common.EngineMySQL), adminDSN, fmt.Sprintf("CREATE DATABASE `%s` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci", dbName)); err != nil {
			t.initErr = fmt.Errorf("testdb: create mysql database %q: %w", dbName, err)
			return
		}

		testCfg := *cfg
		testCfg.DBName = dbName
		testCfg.ParseTime = true
		testCfg.AllowNativePasswords = true
		if testCfg.Loc == nil {
			testCfg.Loc = time.UTC
		}
		params := make(map[string]string, len(cfg.Params)+1)
		for k, v := range cfg.Params {
			params[k] = v
		}
		if _, ok := params["charset"]; !ok {
			params["charset"] = "utf8mb4"
		}
		testCfg.Params = params

		t.schema = dbName
		t.adminDSN = adminDSN
		t.source = testCfg.FormatDSN()

	default:
		t.initErr = fmt.Errorf("testdb: unsupported driver %q", t.GetDriver())
	}
}

// Cleanup drops the provisioned Postgres schema or MySQL database.
// It is a no-op for SQLite or if GetSource was never called.
func (t *TestDataSource) Cleanup() error {
	if t.schema == "" || t.adminDSN == "" {
		return nil
	}
	switch t.GetDriver() {
	case common.EnginePostgres:
		return execAdminDDL(string(common.EnginePostgres), t.adminDSN, fmt.Sprintf(`DROP SCHEMA IF EXISTS "%s" CASCADE`, t.schema))
	case common.EngineMySQL:
		return execAdminDDL(string(common.EngineMySQL), t.adminDSN, fmt.Sprintf("DROP DATABASE IF EXISTS `%s`", t.schema))
	default:
		return nil
	}
}

// NewTestDataSource returns a shared in-memory SQLite DB for serial tests,
// or an isolated schema/database when TEST_DB_DRIVER is postgres/mysql.
// Prefer NewUniqueTestDataSource or New(t) when tests run in parallel or mutate schema.
func NewTestDataSource() common.DataSource {
	driver := Driver()
	return &TestDataSource{
		driver:  driver,
		baseDSN: os.Getenv(EnvDSN),
		unique:  driver != common.DBDriver(sqliteDriver),
	}
}

// NewUniqueTestDataSource returns a DataSource with an isolated DB/schema.
// Use for parallel tests to avoid concurrent schema creation on a shared DB.
func NewUniqueTestDataSource() common.DataSource {
	return &TestDataSource{
		driver:  Driver(),
		baseDSN: os.Getenv(EnvDSN),
		unique:  true,
	}
}

// New returns an isolated DataSource and registers cleanup on t.
func New(t testing.TB) common.DataSource {
	t.Helper()
	ds := &TestDataSource{
		driver:  Driver(),
		baseDSN: os.Getenv(EnvDSN),
		unique:  true,
	}
	t.Cleanup(func() {
		_ = ds.Cleanup()
	})
	return ds
}

// OpenSQL opens a *sql.DB connection for the given test DataSource using its
// configured driver.
func OpenSQL(ds common.DataSource) (*sql.DB, error) {
	source, err := ds.GetSource()
	if err != nil {
		return nil, err
	}
	return sql.Open(string(ds.GetDriver()), source)
}

func newTestNamespace() string {
	raw := strings.ReplaceAll(uuid.New().String(), "-", "")
	return "test_" + raw[:16]
}

func execAdminDDL(driver, dsn, stmt string) error {
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(0)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, err = db.ExecContext(ctx, stmt)
	return err
}

func withPostgresSearchPath(baseDSN, schema string) (string, error) {
	trimmed := strings.TrimSpace(baseDSN)
	if strings.HasPrefix(trimmed, "postgres://") || strings.HasPrefix(trimmed, "postgresql://") {
		u, err := url.Parse(trimmed)
		if err != nil {
			return "", err
		}
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		return u.String(), nil
	}
	// Key-value libpq DSN format (e.g. "host=127.0.0.1 user=postgres dbname=postgres sslmode=disable")
	return trimmed + " search_path=" + schema, nil
}
