package apprunner

import "time"

type readinessSnapshot struct {
	runnerID                   string
	initialDesiredStateApplied bool
	summary                    ReadySummary
	controlPlane               ControlPlaneStatus
	workerCount                int
	runningWorkerCount         int
}

func (r *Runner) Health() HealthResponse {
	return HealthResponse{
		Status:    RunnerStatusOK,
		RunnerID:  r.RunnerID(),
		UptimeSec: int64(time.Since(r.startedAt).Seconds()),
	}
}

func (r *Runner) Ready() ReadyResponse {
	snapshot := r.readinessSnapshot()
	return ReadyResponse{
		Status:               decideReadiness(snapshot),
		RunnerID:             snapshot.runnerID,
		InitialReconcileDone: snapshot.initialDesiredStateApplied,
		Summary:              snapshot.summary,
		ControlPlane:         snapshot.controlPlane,
	}
}

func (r *Runner) readinessSnapshot() readinessSnapshot {
	summary := r.registry.Summary()
	r.mu.RLock()
	runnerID := r.runnerID
	initialDesiredStateApplied := r.initialDesiredStateApplied
	reachable, lastSuccessAt := r.controlPlaneHealth.snapshot()
	r.mu.RUnlock()
	workerCount, runningWorkerCount := r.workers.WorkerCounts()

	return readinessSnapshot{
		runnerID:                   runnerID,
		initialDesiredStateApplied: initialDesiredStateApplied,
		summary:                    summary,
		controlPlane: ControlPlaneStatus{
			Reachable:     reachable,
			LastSuccessAt: lastSuccessAt,
		},
		workerCount:        workerCount,
		runningWorkerCount: runningWorkerCount,
	}
}

func decideReadiness(snapshot readinessSnapshot) string {
	switch {
	case !snapshot.initialDesiredStateApplied:
		return RunnerStatusNotReady
	case snapshot.runningWorkerCount == 0:
		return RunnerStatusNotReady
	case snapshot.runningWorkerCount < snapshot.workerCount:
		return RunnerStatusDegraded
	case !snapshot.controlPlane.Reachable:
		return RunnerStatusDegraded
	default:
		return RunnerStatusOK
	}
}
