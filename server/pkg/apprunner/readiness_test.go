package apprunner

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDecideReadiness(t *testing.T) {
	tests := []struct {
		name     string
		snapshot readinessSnapshot
		want     string
	}{
		{
			name: "initial reconcile pending",
			snapshot: readinessSnapshot{
				controlPlane:       ControlPlaneStatus{Reachable: true},
				workerCount:        2,
				runningWorkerCount: 2,
			},
			want: RunnerStatusNotReady,
		},
		{
			name: "no running worker",
			snapshot: readinessSnapshot{
				initialDesiredStateApplied: true,
				controlPlane:               ControlPlaneStatus{Reachable: true},
				workerCount:                2,
			},
			want: RunnerStatusNotReady,
		},
		{
			name: "empty worker pool",
			snapshot: readinessSnapshot{
				initialDesiredStateApplied: true,
				controlPlane:               ControlPlaneStatus{Reachable: true},
			},
			want: RunnerStatusNotReady,
		},
		{
			name: "part of the worker pool is down",
			snapshot: readinessSnapshot{
				initialDesiredStateApplied: true,
				controlPlane:               ControlPlaneStatus{Reachable: true},
				workerCount:                3,
				runningWorkerCount:         2,
			},
			want: RunnerStatusDegraded,
		},
		{
			name: "control plane is unreachable",
			snapshot: readinessSnapshot{
				initialDesiredStateApplied: true,
				workerCount:                2,
				runningWorkerCount:         2,
			},
			want: RunnerStatusDegraded,
		},
		{
			name: "healthy runtime",
			snapshot: readinessSnapshot{
				initialDesiredStateApplied: true,
				controlPlane:               ControlPlaneStatus{Reachable: true},
				workerCount:                2,
				runningWorkerCount:         2,
			},
			want: RunnerStatusOK,
		},
		{
			name: "deployment summary does not gate the pod",
			snapshot: readinessSnapshot{
				initialDesiredStateApplied: true,
				summary: ReadySummary{
					AssignedDeployments: 10,
					ReadyDeployments:    0,
					UnreadyDeployments:  10,
				},
				controlPlane:       ControlPlaneStatus{Reachable: true},
				workerCount:        2,
				runningWorkerCount: 2,
			},
			want: RunnerStatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, decideReadiness(tt.snapshot))
		})
	}
}

func TestReadyDegradesWhilePartOfThePoolIsDown(t *testing.T) {
	tests := []struct {
		name       string
		poolSize   int32
		dieWorker  string
		wantStatus string
	}{
		{
			name:       "surviving workers keep serving",
			poolSize:   3,
			dieWorker:  "2",
			wantStatus: RunnerStatusDegraded,
		},
		{
			name:       "no live worker is not ready",
			poolSize:   1,
			dieWorker:  "0",
			wantStatus: RunnerStatusNotReady,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("APPRUNNER_TEST_DIE_WORKER", tt.dieWorker)
			cfg := testRunnerConfig(t)
			cfg.Advanced.Graphon.WorkerPoolSize = tt.poolSize
			runner, err := NewDebugRunner(cfg, testRunnerLogger())
			require.NoError(t, err)
			runner.mu.Lock()
			runner.initialDesiredStateApplied = true
			runner.mu.Unlock()
			runner.markControlPlaneSuccess(time.Now().UTC())
			ctx := t.Context()
			require.NoError(t, runner.workers.Start(ctx))
			defer runner.workers.Stop()

			require.Eventually(t, func() bool {
				return runner.Ready().Status == tt.wantStatus
			}, 10*time.Second, 20*time.Millisecond)
		})
	}
}
