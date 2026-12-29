// Package sandboxpod describes how the gateway addresses a sandbox runtime pod.
package sandboxpod

import (
	"context"
	"time"
)

const DefaultRuntimePort = 5004

// ResolvedPod holds the reachable runtime host and a keep-alive handle bound to
// the resolved SandboxClaim. Calling KeepAlive starts periodic lease renewal
// (including atomic self-healing if Redis drops the lease key while the Claim
// is still published and Ready) and returns a stop function that joins the
// background renewal goroutine before returning.
type ResolvedPod struct {
	Host      string
	KeepAlive func(ctx context.Context, maxInterval time.Duration) func()
}

// Resolver returns a runtime pod once the sandbox is ready to accept requests.
type Resolver interface {
	EnsureAwake(ctx context.Context, sandboxID string) (ResolvedPod, error)
}
