package migration

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ariga.io/atlas/sql/migrate"
	atlas "ariga.io/atlas/sql/schema"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/schema"
)

// Empty and pre-versioning databases use the same frozen snapshot, never the
// current Ent schema. A failed baseline records nothing and is retryable.
func (r *Runner) baseline(ctx context.Context) error {
	tables, err := schema.CopyTables(r.owner.BaselineTables)
	if err != nil {
		return err
	}
	options := []schema.MigrateOption{r.appRunnerLogDefault()}
	if r.dialect != "postgres" {
		if err := ctx.Err(); err != nil {
			return err
		}
		options = append(options, schema.WithApplyHook(finishSchemaChanges))
	}
	m, err := schema.NewMigrate(entsql.OpenDB(r.dialect, r.db), options...)
	if err != nil {
		return err
	}
	if err := m.Create(ctx, tables...); err != nil {
		return fmt.Errorf("converge frozen %s baseline: %w", r.owner.Name, err)
	}
	if err := r.diff(ctx, r.db, r.owner.BaselineTables); err != nil {
		return fmt.Errorf("baseline did not converge; nothing recorded: %w", err)
	}
	f := r.files[0]
	return r.store(r.db).WriteRevision(ctx, &migrate.Revision{Version: f.Version(), Description: f.Desc(), Type: migrate.RevisionTypeBaseline, ExecutedAt: time.Now().UTC()})
}

func finishSchemaChanges(next schema.Applier) schema.Applier {
	return schema.ApplyFunc(func(ctx context.Context, conn dialect.ExecQuerier, plan *migrate.Plan) error {
		for _, change := range plan.Changes {
			if err := ctx.Err(); err != nil {
				return err
			}
			single := *plan
			single.Changes = []*migrate.Change{change}
			if err := next.Apply(context.WithoutCancel(ctx), conn, &single); err != nil {
				return err
			}
		}
		return nil
	})
}

// MySQL reports the legacy DEFAULT (CURRENT_TIMESTAMP(6)) as (now(6)).
// Treat them as equal so takeover does not repeatedly alter a live log table.
func (r *Runner) appRunnerLogDefault() schema.MigrateOption {
	return schema.WithDiffHook(func(next schema.Differ) schema.Differ {
		return schema.DiffFunc(func(current, desired *atlas.Schema) ([]atlas.Change, error) {
			if r.engine == "mysql" && r.owner.Name == "enterprise" {
				from, fromOK := current.Table("app_deploy_runner_logs")
				to, toOK := desired.Table("app_deploy_runner_logs")
				if fromOK && toOK {
					x, xOK := from.Column("created_at")
					y, yOK := to.Column("created_at")
					if xOK && yOK {
						a, aOK := x.Default.(*atlas.RawExpr)
						b, bOK := y.Default.(*atlas.RawExpr)
						if aOK && bOK && strings.EqualFold(a.X, "(now(6))") && strings.EqualFold(b.X, "(CURRENT_TIMESTAMP(6))") {
							x.Default = y.Default
						}
					}
				}
			}
			return next.Diff(current, desired)
		})
	})
}
