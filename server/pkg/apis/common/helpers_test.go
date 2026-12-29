package common

import (
	"testing"
)

func TestConfigFromDbInstance_Postgres(t *testing.T) {
	inst := &DbInstance{
		Engine: "postgres",
		Host:   "localhost",
		Port:   5432,
	}

	ref := &DatabaseRef{
		Name:     "mydb",
		User:     "pg_user",
		Password: "pg_pass",
	}

	ds, err := ConfigFromDbInstance(inst, ref)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	pg, ok := ds.(*PostgresDataSource)
	if !ok {
		t.Fatalf("expected *PostgresDataSource, got %T", ds)
	}
	if pg.User != "pg_user" {
		t.Errorf("User = %q, want %q", pg.User, "pg_user")
	}
	if pg.Password != "pg_pass" {
		t.Errorf("Password = %q, want %q", pg.Password, "pg_pass")
	}
	if pg.DbName != "mydb" {
		t.Errorf("DbName = %q, want %q", pg.DbName, "mydb")
	}
	if pg.Host != "localhost" {
		t.Errorf("Host = %q, want %q", pg.Host, "localhost")
	}
	if pg.Port != 5432 {
		t.Errorf("Port = %d, want %d", pg.Port, 5432)
	}
}

func TestConfigFromDbInstance_MySQL(t *testing.T) {
	inst := &DbInstance{
		Engine: "mysql",
		Host:   "localhost",
		Port:   3306,
	}

	ref := &DatabaseRef{
		Name:     "mydb",
		User:     "mysql_user",
		Password: "mysql_pass",
	}

	ds, err := ConfigFromDbInstance(inst, ref)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	my, ok := ds.(*MySQLDataSource)
	if !ok {
		t.Fatalf("expected *MySQLDataSource, got %T", ds)
	}
	if my.User != "mysql_user" {
		t.Errorf("User = %q, want %q", my.User, "mysql_user")
	}
	if my.Password != "mysql_pass" {
		t.Errorf("Password = %q, want %q", my.Password, "mysql_pass")
	}
	if my.DbName != "mydb" {
		t.Errorf("DbName = %q, want %q", my.DbName, "mydb")
	}
}

func TestConfigFromDbInstance_TiDB(t *testing.T) {
	inst := &DbInstance{
		Engine: "tidb",
		Host:   "tidb-host",
		Port:   4000,
	}

	ref := &DatabaseRef{
		Name:     "tidb_db",
		User:     "tidb_user",
		Password: "tidb_pass",
	}

	ds, err := ConfigFromDbInstance(inst, ref)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	my, ok := ds.(*MySQLDataSource)
	if !ok {
		t.Fatalf("expected *MySQLDataSource, got %T", ds)
	}
	if my.User != "tidb_user" {
		t.Errorf("User = %q, want %q", my.User, "tidb_user")
	}
}

func TestConfigFromDbInstance_DefaultEngine(t *testing.T) {
	inst := &DbInstance{
		Host: "localhost",
		Port: 5432,
	}

	ref := &DatabaseRef{
		Name:     "mydb",
		User:     "user",
		Password: "pass",
	}

	ds, err := ConfigFromDbInstance(inst, ref)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, ok := ds.(*PostgresDataSource); !ok {
		t.Fatalf("expected *PostgresDataSource for empty engine, got %T", ds)
	}
}

func TestConfigFromDbInstance_UnsupportedEngine(t *testing.T) {
	inst := &DbInstance{Engine: "sqlite"}
	ref := &DatabaseRef{Name: "db", User: "u", Password: "p"}

	_, err := ConfigFromDbInstance(inst, ref)
	if err == nil {
		t.Error("expected error for unsupported engine")
	}
}

func TestConfigFromDbInstance_NilArgs(t *testing.T) {
	inst := &DbInstance{}

	if _, err := ConfigFromDbInstance(nil, &DatabaseRef{Name: "db", User: "u", Password: "p"}); err == nil {
		t.Error("expected error for nil dbInstance")
	}
	if _, err := ConfigFromDbInstance(inst, nil); err == nil {
		t.Error("expected error for nil dbRef")
	}
}

func TestConfigFromDbInstance_PerDbCredentials_Isolation(t *testing.T) {
	inst := &DbInstance{
		Engine: "postgres",
		Host:   "shared-host",
		Port:   5432,
	}

	refA := &DatabaseRef{Name: "db_a", User: "user_a", Password: "pass_a"}
	refB := &DatabaseRef{Name: "db_b", User: "user_b", Password: "pass_b"}

	dsA, err := ConfigFromDbInstance(inst, refA)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	dsB, err := ConfigFromDbInstance(inst, refB)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	pgA := dsA.(*PostgresDataSource)
	pgB := dsB.(*PostgresDataSource)

	if pgA.User != "user_a" || pgA.Password != "pass_a" || pgA.DbName != "db_a" {
		t.Errorf("dsA credentials mismatch: got user=%q pass=%q db=%q", pgA.User, pgA.Password, pgA.DbName)
	}
	if pgB.User != "user_b" || pgB.Password != "pass_b" || pgB.DbName != "db_b" {
		t.Errorf("dsB credentials mismatch: got user=%q pass=%q db=%q", pgB.User, pgB.Password, pgB.DbName)
	}
	if pgA.Host != pgB.Host {
		t.Errorf("expected same host, got %q vs %q", pgA.Host, pgB.Host)
	}
}
