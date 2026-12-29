package migration

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ariga.io/atlas/sql/migrate"
	"ariga.io/atlas/sql/schema"
)

// Atlas omits Hash and PartialHashes from Revision's JSON representation.
type revisionRecord struct {
	Revision      *revisionJSON
	Hash          string
	PartialHashes []string
	FileSHA256    string `json:"-"`
}

// RevisionType marshals as text but has no inverse in the pinned Atlas version.
type revisionJSON struct {
	*migrate.Revision
	Type uint
}

type revisionStore struct {
	r    *Runner
	q    schema.ExecQuerier
	last *migrate.Revision
}

var _ migrate.RevisionReadWriter = (*revisionStore)(nil)

func (r *Runner) store(q schema.ExecQuerier) *revisionStore {
	return &revisionStore{r: r, q: q}
}

func (r *Runner) bind(query string) string {
	if r.dialect != "postgres" {
		return query
	}
	parts := strings.Split(query, "?")
	var b strings.Builder
	b.WriteString(parts[0])
	for i, p := range parts[1:] {
		fmt.Fprintf(&b, "$%d%s", i+1, p)
	}
	return b.String()
}

func (s *revisionStore) Ident() *migrate.TableIdent {
	return &migrate.TableIdent{Name: s.r.table(), Schema: s.r.schema}
}

func (r *Runner) initRevisions(ctx context.Context) error {
	data := "longtext" // Partial hashes and the failed statement can exceed TEXT's 64 KB.
	if r.dialect == "postgres" {
		data = "text"
	}
	_, err := r.db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS "+r.table()+" (version varchar(32) PRIMARY KEY, data "+data+" NOT NULL, file_sha256 varchar(64) NOT NULL)")
	return err
}

func (s *revisionStore) records(ctx context.Context) ([]revisionRecord, error) {
	rows, err := s.q.QueryContext(ctx, "SELECT data, file_sha256 FROM "+s.r.table()+" ORDER BY version")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []revisionRecord
	for rows.Next() {
		var b []byte
		var rec revisionRecord
		if err := rows.Scan(&b, &rec.FileSHA256); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &rec); err != nil {
			return nil, err
		}
		if rec.Revision == nil || rec.Revision.Revision == nil {
			return nil, fmt.Errorf("invalid revision record")
		}
		rec.Revision.Revision.Type = migrate.RevisionType(rec.Revision.Type)
		rec.Revision.Hash, rec.Revision.PartialHashes = rec.Hash, rec.PartialHashes
		records = append(records, rec)
	}
	return records, rows.Err()
}

func (s *revisionStore) ReadRevisions(ctx context.Context) ([]*migrate.Revision, error) {
	records, err := s.records(ctx)
	var revs []*migrate.Revision
	for _, rec := range records {
		revs = append(revs, rec.Revision.Revision)
	}
	return revs, err
}

func (s *revisionStore) ReadRevision(ctx context.Context, version string) (*migrate.Revision, error) {
	revs, err := s.ReadRevisions(ctx)
	if err != nil {
		return nil, err
	}
	for _, rev := range revs {
		if rev.Version == version {
			return rev, nil
		}
	}
	return nil, migrate.ErrRevisionNotExist
}

func (s *revisionStore) WriteRevision(ctx context.Context, rev *migrate.Revision) error {
	diagnostic := rev.Error != ""
	if rev.Applied == rev.Total {
		rev.Error, rev.ErrorStmt = "", ""
	}
	s.last = rev
	hash := ""
	for _, f := range s.r.files {
		if f.Version() == rev.Version {
			hash = fileHash(f)
			break
		}
	}
	if hash == "" {
		return fmt.Errorf("unknown revision %s", rev.Version)
	}
	rec := revisionRecord{Revision: &revisionJSON{rev, uint(rev.Type)}, Hash: rev.Hash, PartialHashes: rev.PartialHashes}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	query := revisionWriteQuery(s.r, diagnostic)
	// Progress must be recorded once its statement ran, even if the run was cancelled.
	_, err = s.q.ExecContext(context.WithoutCancel(ctx), s.r.bind(query), rev.Version, string(b), hash)
	return err
}

func revisionWriteQuery(r *Runner, diagnostic bool) string {
	query := "INSERT INTO " + r.table() + " (version,data,file_sha256) VALUES (?,?,?) ON DUPLICATE KEY UPDATE data=VALUES(data),file_sha256=VALUES(file_sha256)"
	if diagnostic {
		query = "INSERT INTO " + r.table() + " (version,data,file_sha256) VALUES (?,?,?) ON DUPLICATE KEY UPDATE data=IF(CAST(JSON_UNQUOTE(JSON_EXTRACT(data,'$.Revision.Applied')) AS UNSIGNED)=CAST(JSON_UNQUOTE(JSON_EXTRACT(data,'$.Revision.Total')) AS UNSIGNED) AND COALESCE(JSON_UNQUOTE(JSON_EXTRACT(data,'$.Revision.Error')),'')='',data,VALUES(data)),file_sha256=IF(CAST(JSON_UNQUOTE(JSON_EXTRACT(data,'$.Revision.Applied')) AS UNSIGNED)=CAST(JSON_UNQUOTE(JSON_EXTRACT(data,'$.Revision.Total')) AS UNSIGNED) AND COALESCE(JSON_UNQUOTE(JSON_EXTRACT(data,'$.Revision.Error')),'')='',file_sha256,VALUES(file_sha256))"
	}
	if r.dialect == "postgres" {
		query = "INSERT INTO " + r.table() + " (version,data,file_sha256) VALUES (?,?,?) ON CONFLICT(version) DO UPDATE SET data=EXCLUDED.data,file_sha256=EXCLUDED.file_sha256"
		if diagnostic {
			query = "INSERT INTO " + r.table() + " AS existing (version,data,file_sha256) VALUES (?,?,?) ON CONFLICT(version) DO UPDATE SET data=EXCLUDED.data,file_sha256=EXCLUDED.file_sha256 WHERE NOT ((existing.data::jsonb #>> '{Revision,Applied}')::int=(existing.data::jsonb #>> '{Revision,Total}')::int AND COALESCE(existing.data::jsonb #>> '{Revision,Error}','')='')"
		}
	}
	return query
}

func (s *revisionStore) DeleteRevision(ctx context.Context, version string) error {
	_, err := s.q.ExecContext(ctx, s.r.bind("DELETE FROM "+s.r.table()+" WHERE version=?"), version)
	return err
}
