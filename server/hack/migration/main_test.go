package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"ariga.io/atlas/sql/migrate"
	"github.com/stretchr/testify/require"
)

func writeMigration(t *testing.T, dialect, filename, body string) {
	t.Helper()
	path := filepath.Join(root, dialect)
	require.NoError(t, os.MkdirAll(path, 0755))
	d, err := migrate.NewLocalDir(path)
	require.NoError(t, err)
	require.NoError(t, d.WriteFile(filename, []byte(body)))
	sum, err := d.Checksum()
	require.NoError(t, err)
	require.NoError(t, migrate.WriteSumFile(d, sum))
}

func TestIntegrityRejectsUnsafeMigrationHistory(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"valid", "CREATE TABLE t(id int);", ""},
		{"contract", "DROP TABLE t;", "DROP requires"},
		{"multi", "CREATE TABLE t(id int);\nALTER TABLE t ADD a int;", ""},
		{"concurrent", "CREATE INDEX CONCURRENTLY idx ON t(id);", "CONCURRENTLY is unsupported"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			for _, dialect := range []string{"postgres", "mysql"} {
				writeMigration(t, dialect, "20260101000000_baseline.sql", tc.body)
			}
			err := check("", false)
			if tc.want == "" {
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(filepath.Join(root, "mysql", "20260101000000_baseline.sql"), []byte("-- changed"), 0644))
				require.ErrorContains(t, check("", false), "checksum")
			} else {
				require.ErrorContains(t, err, tc.want)
			}
		})
	}
}

func TestGeneratorFailurePreservesBothDialects(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, dialect := range []string{"postgres", "mysql"} {
		writeMigration(t, dialect, "20260101000000_baseline.sql", "-- Baseline\n")
	}
	t.Setenv("MIGRATION_DEV_PG_URL", "")
	require.Error(t, generate(context.Background(), "add_field", false, false))
	require.NoError(t, check("", false))
	entries, err := os.ReadDir(filepath.Join(root, "postgres"))
	require.NoError(t, err)
	require.Len(t, entries, 2, "failed generation must not publish partial SQL or sums")
}

func TestGitHistoryAndNewIDs(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	git := func(args ...string) {
		t.Helper()
		out, err := exec.Command("git", args...).CombinedOutput()
		require.NoError(t, err, "%s", out)
	}
	git("init", "-q")
	require.NoError(t, os.Mkdir("server", 0755))
	require.NoError(t, os.Chdir("server"))
	for _, dialect := range []string{"postgres", "mysql"} {
		writeMigration(t, dialect, "20260101000000_baseline.sql", "-- Baseline\n")
	}
	git("add", ".")
	git("-c", "user.name=Migration Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "baseline")
	require.NoError(t, check("HEAD", true))
	require.ErrorContains(t, check("", true), "-lts requires -base")
	for _, dialect := range []string{"postgres", "mysql"} {
		writeMigration(t, dialect, "20270101000000_later.sql", "-- Later\n")
	}
	require.NoError(t, check("HEAD", false))
	require.ErrorContains(t, check("HEAD", true), "LTS branches must not add migrations")
	for _, dialect := range []string{"postgres", "mysql"} {
		writeMigration(t, dialect, "20250101000000_earlier.sql", "-- Earlier\n")
	}
	require.ErrorContains(t, check("HEAD", false), "must exceed base maximum")
	writeMigration(t, "mysql", "20260101000000_baseline.sql", "-- changed\n")
	require.ErrorContains(t, check("HEAD", false), "immutable")
}
