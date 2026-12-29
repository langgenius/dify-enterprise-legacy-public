package workerpool

import "sync"

// Group runs functions concurrently with an optional concurrency limit.
// It collects the first error but always waits for all goroutines to finish.
type Group struct {
	sem chan struct{}
	wg  sync.WaitGroup
	mu  sync.Mutex
	err error
}

// New creates a Group. If limit <= 0, concurrency is unbounded.
func New(limit int) *Group {
	var sem chan struct{}
	if limit > 0 {
		sem = make(chan struct{}, limit)
	}
	return &Group{sem: sem}
}

// Go runs fn in a goroutine and records the first error.
func (g *Group) Go(fn func() error) {
	if fn == nil {
		return
	}
	g.wg.Add(1)
	if g.sem != nil {
		g.sem <- struct{}{}
	}
	go func() {
		defer g.wg.Done()
		if g.sem != nil {
			defer func() { <-g.sem }()
		}
		if err := fn(); err != nil {
			g.mu.Lock()
			if g.err == nil {
				g.err = err
			}
			g.mu.Unlock()
		}
	}()
}

// Wait blocks until all goroutines finish and returns the first error, if any.
func (g *Group) Wait() error {
	g.wg.Wait()
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.err
}
