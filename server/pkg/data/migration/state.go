package migration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"

	"ariga.io/atlas/sql/migrate"
)

type Status struct {
	Engine       string              `json:"engine"`
	State        string              `json:"state"`
	Applied      []int64             `json:"applied"`
	Embedded     []int64             `json:"embedded"`
	Pending      []int64             `json:"pending"`
	Partial      []string            `json:"partial"`
	Unknown      []string            `json:"unknown"`
	HashMismatch []string            `json:"hash_mismatch"`
	Revisions    []*migrate.Revision `json:"revisions"`
}

func fileHash(f migrate.File) string {
	sum := sha256.Sum256(f.Bytes())
	return hex.EncodeToString(sum[:])
}

// Status and Check never create metadata, acquire locks or write revisions.
func (r *Runner) Status(ctx context.Context) (*Status, error) {
	query := "SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE()"
	if r.dialect == "postgres" {
		query = "SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema()"
	}
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	tables := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		tables[name] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	s := &Status{Engine: r.engine, State: "empty"}
	for _, t := range r.owner.BaselineTables {
		if tables[t.Name] {
			s.State = "legacy"
		}
	}
	known := map[string]migrate.File{}
	for _, f := range r.files {
		known[f.Version()] = f
		id, err := strconv.ParseInt(f.Version(), 10, 64)
		if err != nil {
			return nil, err
		}
		s.Embedded = append(s.Embedded, id)
	}
	done := map[string]bool{}
	if tables[r.table()] {
		store := r.store(r.db)
		revs, err := store.records(ctx)
		if err != nil {
			return nil, err
		}
		if len(revs) > 0 {
			s.State = "managed"
		}
		for _, rec := range revs {
			rev := rec.Revision.Revision
			s.Revisions = append(s.Revisions, rev)
			f, ok := known[rev.Version]
			if !ok {
				s.Unknown = append(s.Unknown, rev.Version)
			}
			if rev.Applied == rev.Total {
				done[rev.Version] = true
				id, _ := strconv.ParseInt(rev.Version, 10, 64)
				s.Applied = append(s.Applied, id)
				if ok && rec.FileSHA256 != fileHash(f) {
					s.HashMismatch = append(s.HashMismatch, rev.Version)
				}
			} else {
				s.Partial = append(s.Partial, rev.Version)
			}
		}
	}
	for _, f := range r.files {
		if !done[f.Version()] {
			id, _ := strconv.ParseInt(f.Version(), 10, 64)
			s.Pending = append(s.Pending, id)
		}
	}
	return s, nil
}

func (r *Runner) Check(ctx context.Context) error {
	s, err := r.Status(ctx)
	if err != nil {
		return err
	}
	if s.State != "managed" || len(s.Pending)+len(s.Unknown)+len(s.HashMismatch)+len(s.Partial) > 0 {
		return fmt.Errorf("%s schema is not ready (state=%s pending=%v partial=%v unknown=%v hash_mismatch=%v); run %s migrate up before starting the application", r.owner.Name, s.State, s.Pending, s.Partial, s.Unknown, s.HashMismatch, r.owner.Name)
	}
	return nil
}

// checkHistory rejects histories this binary must not touch. Versions apply strictly
// in order: LTS branches never add migrations, so an unapplied file older than
// the newest applied one means the database came from a divergent branch.
func (r *Runner) checkHistory(s *Status) error {
	if len(s.Unknown) > 0 {
		return fmt.Errorf("database has versions unknown to this binary: %v", s.Unknown)
	}
	if len(s.HashMismatch) > 0 {
		return fmt.Errorf("completed migration SHA-256 mismatch: %v", s.HashMismatch)
	}
	if len(s.Applied) > 0 {
		latest := slices.Max(s.Applied)
		if i := slices.IndexFunc(s.Pending, func(v int64) bool { return v < latest }); i >= 0 {
			return fmt.Errorf("pending migration %d is older than applied %d; out-of-order history is unsupported", s.Pending[i], latest)
		}
	}
	return nil
}
