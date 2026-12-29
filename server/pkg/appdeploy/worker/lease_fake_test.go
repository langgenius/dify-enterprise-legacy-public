package worker

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

type workerLease struct {
	releases            atomic.Int32
	extends             atomic.Int32
	extendErr           error
	releaseCtxCancelled atomic.Bool
}

func (l *workerLease) Extend(context.Context, time.Duration) error {
	l.extends.Add(1)
	return l.extendErr
}

func (l *workerLease) Release(ctx context.Context) error {
	l.releases.Add(1)
	l.releaseCtxCancelled.Store(ctx.Err() != nil)
	return nil
}

type workerLeaseProvider struct {
	lease    biz.Lease
	acquired bool
	err      error
	calls    atomic.Int32
}

func (p *workerLeaseProvider) TryAcquire(context.Context, string, time.Duration) (biz.Lease, bool, error) {
	p.calls.Add(1)
	return p.lease, p.acquired, p.err
}
