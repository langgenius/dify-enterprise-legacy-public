package apprunner

import (
	"sync"
	"time"
)

type controlPlaneHealth struct {
	mu            sync.RWMutex
	reachable     bool
	lastSuccessAt *time.Time
}

func (h *controlPlaneHealth) markSuccess(at time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reachable = true
	h.lastSuccessAt = &at
}

func (h *controlPlaneHealth) markFailure() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reachable = false
}

func (h *controlPlaneHealth) snapshot() (bool, *time.Time) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.reachable, h.lastSuccessAt
}

// These keep the runner state and the exported gauges in step; nothing should
// update one without the other.
func (r *Runner) markControlPlaneSuccess(observedAt time.Time) {
	r.controlPlaneHealth.markSuccess(observedAt)
	r.metrics.SetControlPlaneReachable(true)
	r.metrics.SetControlPlaneLastSuccess(observedAt)
}

func (r *Runner) markControlPlaneFailure() {
	r.controlPlaneHealth.markFailure()
	r.metrics.SetControlPlaneReachable(false)
}
