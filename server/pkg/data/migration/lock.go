package migration

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

var leaseTTL = 60 * time.Second // Tests shorten it.

type lease struct {
	r      *Runner
	owner  string
	cancel context.CancelCauseFunc
	stop   context.CancelFunc
	done   chan struct{}
}

func (r *Runner) lockTable() string { return r.owner.Name + "_schema_lock" }
func (r *Runner) clock() string {
	if r.dialect == "postgres" {
		return "clock_timestamp()"
	}
	return "UTC_TIMESTAMP(6)" // NOW(6) follows the session time zone, including DST jumps.
}
func (r *Runner) deadline() string {
	if r.dialect == "postgres" {
		return fmt.Sprintf("clock_timestamp() + interval '%d seconds'", int(leaseTTL.Seconds()))
	}
	return fmt.Sprintf("DATE_ADD(UTC_TIMESTAMP(6), INTERVAL %d SECOND)", int(leaseTTL.Seconds()))
}

func (r *Runner) acquire(ctx context.Context) (*lease, context.Context, error) {
	timestamp := "datetime(6)"
	if r.dialect == "postgres" {
		timestamp = "timestamptz"
	}
	create := "CREATE TABLE IF NOT EXISTS " + r.lockTable() + " (id int PRIMARY KEY,owner varchar(64) NOT NULL,expires_at " + timestamp + " NOT NULL)"
	if _, err := r.db.ExecContext(ctx, create); err != nil {
		// PostgreSQL's IF NOT EXISTS still races in pg_type/pg_class on
		// simultaneous first startup. Retry after the winning CREATE commits.
		var pg *pq.Error
		if !errors.As(err, &pg) || (pg.Code != "23505" && pg.Code != "42P07" && pg.Code != "42710") {
			return nil, ctx, err
		}
		if _, err := r.db.ExecContext(ctx, create); err != nil {
			return nil, ctx, err
		}
	}
	insert := "INSERT INTO " + r.lockTable() + " VALUES (1,'','1970-01-02') ON DUPLICATE KEY UPDATE id=id"
	if r.dialect == "postgres" {
		insert = "INSERT INTO " + r.lockTable() + " VALUES (1,'','1970-01-02') ON CONFLICT(id) DO NOTHING"
	}
	if _, err := r.db.ExecContext(ctx, insert); err != nil {
		return nil, ctx, err
	}
	owner := uuid.NewString()
	for {
		res, err := r.db.ExecContext(ctx, r.bind("UPDATE "+r.lockTable()+" SET owner=?,expires_at="+r.deadline()+" WHERE id=1 AND expires_at<="+r.clock()), owner)
		if err != nil {
			return nil, ctx, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return nil, ctx, err
		}
		if n == 1 {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	l := &lease{r: r, owner: owner, done: make(chan struct{})}
	// The heartbeat outlives caller cancellation: a MySQL statement already sent
	// keeps running, so the lease is held until release records its progress.
	heartbeat, stop := context.WithCancel(context.WithoutCancel(ctx))
	l.stop = stop
	ctx, l.cancel = context.WithCancelCause(ctx)
	go func() {
		defer close(l.done)
		ticker := time.NewTicker(leaseTTL / 3)
		defer ticker.Stop()
		for {
			select {
			case <-heartbeat.Done():
				return
			case <-ticker.C:
				if err := l.renew(heartbeat); err != nil {
					l.cancel(fmt.Errorf("migration lease lost: %w", err))
					return
				}
			}
		}
	}()
	return l, ctx, nil
}

func (l *lease) renew(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, leaseTTL/3)
	defer cancel()
	res, err := l.r.db.ExecContext(ctx, l.r.bind("UPDATE "+l.r.lockTable()+" SET expires_at="+l.r.deadline()+" WHERE id=1 AND owner=? AND expires_at>"+l.r.clock()), l.owner)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return errors.New("migration lease lost during heartbeat")
	}
	return err
}

func (l *lease) release() error {
	l.stop()
	<-l.done
	l.cancel(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := l.r.db.ExecContext(ctx, l.r.bind("UPDATE "+l.r.lockTable()+" SET expires_at="+l.r.clock()+" WHERE id=1 AND owner=?"), l.owner)
	return err
}
