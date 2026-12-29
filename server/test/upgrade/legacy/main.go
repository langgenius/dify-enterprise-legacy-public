// Command legacy is built inside the historical tag's module, never against
// HEAD. It invokes the exact Schema.Create used by that release's client.
package main

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"os"
	"strings"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"

	auditmigrate "github.com/langgenius/dify-enterprise/pkg/data/audit/ent/migrate"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/migrate"
)

//go:embed seed.sql
var seed string

//go:embed seed-audit.sql
var auditSeed string

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	driver := os.Getenv("ENTERPRISE_TEST_DB_ENGINE")
	if driver == "tidb" {
		driver = "mysql"
	}
	dsn := os.Getenv("ENTERPRISE_UPGRADE_DSN")
	if dsn == "" {
		return fmt.Errorf("ENTERPRISE_UPGRADE_DSN is required")
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return fmt.Errorf("invalid legacy database configuration")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	drv := entsql.OpenDB(driver, db)
	if os.Getenv("ENTERPRISE_UPGRADE_OWNER") == "audit" {
		err = auditmigrate.NewSchema(drv).Create(ctx)
		seed = auditSeed
	} else {
		err = migrate.NewSchema(drv).Create(ctx)
	}
	if err != nil {
		return err
	}
	key := "\"key\""
	if driver == "mysql" {
		key = "`key`"
	}
	for _, statement := range strings.Split(strings.ReplaceAll(seed, "KEY_COLUMN", key), ";") {
		if strings.TrimSpace(statement) == "" {
			continue
		}
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}
