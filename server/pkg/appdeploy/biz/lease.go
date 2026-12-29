package biz

import (
	"context"
	"time"
)

// Lease is a best-effort claim on a named piece of background work, held while a
// replica runs it and released when it is done.
//
// A lease is an efficiency device, never an authority: it keeps replicas from
// repeating the same sweep, and nothing more. Work that must not happen twice
// says so with a fenced write — a compare-and-set on a version, or a WHERE that
// only matches the state it expects — because a lease can always be lost to a
// pause, a clock, or an unreachable Redis at the moment it mattered.
type Lease interface {
	Extend(context.Context, time.Duration) error
	Release(context.Context) error
}

type LeaseProvider interface {
	TryAcquire(context.Context, string, time.Duration) (Lease, bool, error)
}
