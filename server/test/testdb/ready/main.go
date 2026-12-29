// Command ready waits for a real SQL query, not just a listening TCP port.
package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"
)

func main() {
	driver := os.Getenv("ENTERPRISE_TEST_DB_ENGINE")
	if driver == "tidb" {
		driver = "mysql"
	}
	db, err := sql.Open(driver, os.Getenv("ENTERPRISE_TEST_DB_ADMIN_DSN"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid integration database configuration")
		os.Exit(1)
	}
	defer db.Close()
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		var one int
		err = db.QueryRowContext(ctx, "SELECT 1").Scan(&one)
		cancel()
		if err == nil && one == 1 {
			return
		}
		time.Sleep(time.Second)
	}
	fmt.Fprintln(os.Stderr, "database SQL readiness timed out")
	os.Exit(1)
}
