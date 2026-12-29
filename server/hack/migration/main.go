// Command migration generates and validates reviewable Enterprise migrations.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"ariga.io/atlas/sql/migrate"
	"ariga.io/atlas/sql/sqlclient"
	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/schema"
	_ "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	_ "github.com/lib/pq"

	auditschema "github.com/langgenius/dify-enterprise/pkg/data/audit/ent/migrate"
	entschema "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/migrate"
)

var root = "migrations/enterprise"

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)
var dropPattern = regexp.MustCompile(`(?i)\bDROP\s+(TABLE|COLUMN|INDEX|CONSTRAINT)\b`)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) < 2 {
		return errors.New("usage: migration generate -name <name> [-empty] | check [-base <git-ref> [-lts]] [-replay]")
	}
	f := flag.NewFlagSet(os.Args[1], flag.ContinueOnError)
	name := f.String("name", "", "lowercase migration name")
	empty := f.Bool("empty", false, "generate a hand-written migration template")
	base := f.String("base", "", "Git base for immutable history and ID checks")
	replay := f.Bool("replay", false, "replay on PostgreSQL and TiDB and require no Ent diff")
	lts := f.Bool("lts", false, "reject any migration added since -base; LTS branches never change schema")
	owner := f.String("db", "", "database owner: enterprise or audit; check defaults to both")
	if err := f.Parse(os.Args[2:]); err != nil {
		return err
	}
	if *owner != "" && *owner != "enterprise" && *owner != "audit" {
		return errors.New("-db must be enterprise or audit")
	}
	root = "migrations/enterprise"
	if *owner != "" {
		root = "migrations/" + *owner
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	switch os.Args[1] {
	case "generate":
		if !namePattern.MatchString(*name) || slices.Contains([]string{"tmp", "wip", "test", "changes", "migration"}, *name) {
			return errors.New("provide a meaningful lowercase underscore-separated -name")
		}
		return generate(ctx, *name, *empty, false)
	case "check":
		owners := []string{"enterprise", "audit"}
		if *owner != "" {
			owners = []string{*owner}
		}
		for _, owner := range owners {
			root = "migrations/" + owner
			if err := check(*base, *lts); err != nil {
				return err
			}
			if *replay {
				if err := generate(ctx, "check", false, true); err != nil {
					return err
				}
			}
		}
		return nil
	case "hash":
		for _, engine := range []string{"postgres", "mysql"} {
			dir, err := migrate.NewLocalDir(filepath.Join(root, engine))
			if err != nil {
				return err
			}
			sum, err := dir.Checksum()
			if err != nil {
				return err
			}
			if err := migrate.WriteSumFile(dir, sum); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("unknown subcommand %q", os.Args[1])
	}
}

func generate(ctx context.Context, name string, empty, checkOnly bool) error {
	if err := os.MkdirAll(filepath.Dir(root), 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(root), ".enterprise-gen-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if _, err := os.Stat(root); err == nil {
		if err := os.CopyFS(stage, os.DirFS(root)); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	id := time.Now().UTC().Format("20060102150405")
	filename := id + "_" + name + ".sql"
	for _, dialect := range []string{"postgres", "mysql"} {
		path := filepath.Join(stage, dialect)
		if err := os.MkdirAll(path, 0755); err != nil {
			return err
		}
		dir, err := migrate.NewLocalDir(path)
		if err != nil {
			return err
		}
		files, err := dir.Files()
		if err != nil {
			return err
		}
		if len(files) > 0 && id <= files[len(files)-1].Version() {
			return errors.New("new ID must be greater than existing IDs; wait or rebase before generating")
		}
		if !empty {
			err = onScratch(ctx, dialect, func(c *sqlclient.Client) error {
				source := entschema.Tables
				if filepath.Base(root) == "audit" {
					source = auditschema.Tables
				}
				tables, err := schema.CopyTables(source)
				if err != nil {
					return err
				}
				opts := []schema.MigrateOption{
					schema.WithDir(dir), schema.WithFormatter(migrate.DefaultFormatter),
					schema.WithMigrationMode(schema.ModeReplay), schema.WithDropColumn(true), schema.WithDropIndex(true),
				}
				m, err := schema.NewMigrate(entsql.OpenDB(dialect, c.DB),
					opts...)
				if err != nil {
					return err
				}
				return m.NamedDiff(ctx, name, tables...)
			})
			if err != nil {
				return fmt.Errorf("%s generation: %w", dialect, err)
			}
		}
		after, err := dir.Files()
		if err != nil {
			return err
		}
		if checkOnly {
			if len(after) != len(files) {
				return fmt.Errorf("%s replay differs from Ent; generate a migration", dialect)
			}
			fmt.Printf("%s replay: no schema drift\n", dialect)
			continue
		}
		body := []byte("-- No schema changes for this dialect.\n")
		if len(after) > len(files) {
			generated := after[len(after)-1]
			body = generated.Bytes()
			if err := os.Remove(filepath.Join(path, generated.Name())); err != nil {
				return err
			}
		}
		f := migrate.NewLocalFile(filename, body)
		statements, err := f.Stmts()
		if err != nil {
			return err
		}
		if err := dir.WriteFile(filename, body); err != nil {
			return err
		}
		sum, err := dir.Checksum()
		if err != nil {
			return err
		}
		if err := migrate.WriteSumFile(dir, sum); err != nil {
			return err
		}
		fmt.Printf("%s/%s: %d statements\n", dialect, filename, len(statements))
	}
	if checkOnly {
		return nil
	}
	// All SQL and sums are ready before touching the working tree. Rename on the
	// same filesystem, restoring the original tree if the second rename fails.
	backup := root + ".previous-" + uuid.NewString()
	_, err = os.Stat(root)
	hadRoot := err == nil
	if hadRoot {
		if err := os.Rename(root, backup); err != nil {
			return err
		}
	}
	if err := os.Rename(stage, root); err != nil {
		if hadRoot {
			return errors.Join(err, os.Rename(backup, root))
		}
		return err
	}
	return os.RemoveAll(backup)
}

func onScratch(ctx context.Context, dialect string, fn func(*sqlclient.Client) error) error {
	devURL := os.Getenv("MIGRATION_DEV_PG_URL")
	if dialect == "mysql" {
		devURL = os.Getenv("MIGRATION_DEV_TIDB_URL")
	}
	if devURL == "" {
		return errors.New("MIGRATION_DEV_PG_URL and MIGRATION_DEV_TIDB_URL are required; use make migration")
	}
	admin, err := sqlclient.Open(ctx, devURL)
	if err != nil {
		return err
	}
	defer admin.Close()
	if dialect == "mysql" {
		var version string
		if err := admin.DB.QueryRowContext(ctx, "SELECT version()").Scan(&version); err != nil {
			return err
		}
		if !strings.Contains(version, "TiDB") {
			return errors.New("mysql migrations must be generated on TiDB, not MySQL")
		}
	}
	name := "enterprise_migration_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quoted := `"` + name + `"`
	if dialect == "mysql" {
		quoted = "`" + name + "`"
	}
	if _, err := admin.DB.ExecContext(ctx, "CREATE DATABASE "+quoted); err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := admin.DB.ExecContext(cleanup, "DROP DATABASE "+quoted); err != nil {
			fmt.Fprintln(os.Stderr, "drop migration scratch database:", err)
		}
	}()
	u, err := url.Parse(devURL)
	if err != nil {
		return err
	}
	u.Path = "/" + name
	c, err := sqlclient.Open(ctx, u.String())
	if err != nil {
		return err
	}
	defer c.Close()
	return fn(c)
}

func check(base string, lts bool) error {
	if lts && base == "" {
		return errors.New("-lts requires -base")
	}
	var ids []string
	for _, dialect := range []string{"postgres", "mysql"} {
		dir, err := migrate.NewLocalDir(filepath.Join(root, dialect))
		if err != nil {
			return err
		}
		if err := migrate.Validate(dir); err != nil {
			return fmt.Errorf("%s checksum: %w", dialect, err)
		}
		files, err := dir.Files()
		if err != nil {
			return err
		}
		if len(files) == 0 {
			return fmt.Errorf("%s has no baseline", dialect)
		}
		var current []string
		for _, file := range files {
			id := file.Version()
			if len(id) != 14 {
				return fmt.Errorf("%s: expected 14 digit ID", file.Name())
			}
			if _, err := strconv.ParseInt(id, 10, 64); err != nil || slices.Contains(current, id) {
				return fmt.Errorf("%s: invalid or duplicate ID", file.Name())
			}
			current = append(current, id)
			body := string(file.Bytes())
			if dropPattern.MatchString(body) && !hasReason(body, "contract") {
				return fmt.Errorf("%s: DROP requires -- contract: <reason>", file.Name())
			}
			if _, err := file.Stmts(); err != nil {
				return err
			}
			if dialect == "postgres" && strings.Contains(strings.ToUpper(body), "CREATE INDEX CONCURRENTLY") {
				return fmt.Errorf("%s: PostgreSQL files run in a transaction; CONCURRENTLY is unsupported", file.Name())
			}
		}
		if ids != nil && !slices.Equal(ids, current) {
			return errors.New("postgres/mysql migration ID sets differ")
		}
		ids = current
	}
	if base != "" {
		if err := checkHistory(base, lts); err != nil {
			return err
		}
	}
	fmt.Println("migration integrity, dialect IDs and lint: passed")
	return nil
}

func hasReason(body, label string) bool {
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "-- "+label+":") && strings.TrimSpace(strings.TrimPrefix(line, "-- "+label+":")) != "" {
			return true
		}
	}
	return false
}

func checkHistory(base string, lts bool) error {
	cmd := exec.Command("git", "ls-tree", "-r", "--name-only", base, "--", "server/"+root)
	cmd.Dir = ".."
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("read Git base: %w", err)
	}
	maxID := ""
	known := map[string]bool{}
	for _, path := range strings.Fields(string(out)) {
		if !strings.HasSuffix(path, ".sql") && !strings.HasSuffix(path, "/baseline/tables.go") {
			continue // atlas.sum must change when a migration is added.
		}
		cmd := exec.Command("git", "show", base+":"+path)
		old, err := cmd.Output()
		if err != nil {
			return err
		}
		local := strings.TrimPrefix(path, "server/")
		now, err := os.ReadFile(local)
		if err != nil || string(old) != string(now) {
			return fmt.Errorf("published migration history is immutable: %s", path)
		}
		known[local] = true
		if strings.HasSuffix(path, ".sql") {
			id := strings.Split(filepath.Base(path), "_")[0]
			if id > maxID {
				maxID = id
			}
		}
	}
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".sql") && !known[path] {
			if lts {
				return fmt.Errorf("%s: LTS branches must not add migrations", path)
			}
			if strings.Split(d.Name(), "_")[0] <= maxID {
				return fmt.Errorf("%s: new migration ID must exceed base maximum %s", path, maxID)
			}
		}
		return nil
	})
}
