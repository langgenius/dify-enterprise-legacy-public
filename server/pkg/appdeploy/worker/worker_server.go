package worker

import (
	"context"
	"errors"
	"sync"
)

type Server struct {
	workers []*loop

	mu      sync.Mutex
	started bool
	stopped bool
}

func NewServer(
	reaper *DeploymentReaperWorker,
	convergence *EnvironmentConvergenceWorker,
	appRunnerLogCleanup *AppRunnerLogCleanupWorker,
) *Server {
	return &Server{
		workers: []*loop{convergence.loop, reaper.loop, appRunnerLogCleanup.loop},
	}
}

func (s *Server) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started || s.stopped {
		return nil
	}
	s.started = true
	for _, worker := range s.workers {
		worker.Start(ctx)
	}
	return nil
}

func (s *Server) Stop(ctx context.Context) error {
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
	return s.stopWorkers(ctx)
}

func (s *Server) stopWorkers(ctx context.Context) error {
	for _, worker := range s.workers {
		worker.requestStop()
	}
	waits := make([]error, len(s.workers))
	for i, worker := range s.workers {
		waits[i] = worker.wait(ctx)
	}
	return errors.Join(waits...)
}
