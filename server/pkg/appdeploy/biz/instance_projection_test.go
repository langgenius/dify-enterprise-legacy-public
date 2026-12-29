package biz

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

var instanceNow = time.Date(2026, time.August, 21, 12, 0, 0, 0, time.UTC)

func instanceAgo(d time.Duration) *time.Time {
	return new(instanceNow.Add(-d))
}

func instanceThresholds() InstanceStateThresholds {
	return InstanceStateThresholds{
		Stale:       150 * time.Second,
		AckGrace:    120 * time.Second,
		ReloadGrace: 120 * time.Second,
	}
}

// servingInstance is a deployment serving assignment revision 4 on a runner
// that reconciled a moment ago and has acknowledged it: the state every row
// below perturbs one fact of.
func servingInstance() instanceProjection {
	return instanceProjection{
		Control: DeploymentControlState{
			ServingRevisionID: new(uuid.New()),
			Admission:         AdmissionStateOpen,
			Generation:        4,
		},
		Runner: &runnerObservation{
			LastReconcileAt:           instanceAgo(10 * time.Second),
			AppliedAssignmentRevision: 4,
		},
		ServingAssignmentRevision: 4,
		ServingFinalizedAt:        instanceAgo(time.Hour),
		Now:                       instanceNow,
		Thresholds:                instanceThresholds(),
	}
}

func withInstance(change func(*instanceProjection)) instanceProjection {
	projection := servingInstance()
	change(&projection)
	return projection
}

func TestInstanceStateDecisionTable(t *testing.T) {
	tests := []struct {
		name       string
		projection instanceProjection
		want       appdeploy.InstanceState
	}{
		{
			name: "row 1 undeploy candidate in flight",
			projection: withInstance(func(p *instanceProjection) {
				p.Control.CandidateRevisionID = new(uuid.New())
				p.CandidateAction = deploymentActionUndeploy
			}),
			want: appdeploy.InstanceStateStopping,
		},
		{
			name: "row 1 undeploy operation in flight before the candidate is admitted",
			projection: withInstance(func(p *instanceProjection) {
				p.ActiveOperation = &DeploymentOperation{
					Type:   DeploymentOperationTypeUndeploy,
					Status: DeploymentOperationStatusProcessing,
				}
			}),
			want: appdeploy.InstanceStateStopping,
		},
		{
			name: "row 2 first deploy candidate in flight",
			projection: withInstance(func(p *instanceProjection) {
				p.Control.ServingRevisionID = nil
				p.Control.CandidateRevisionID = new(uuid.New())
				p.CandidateAction = deploymentActionDeploy
				p.Runner = nil
			}),
			want: appdeploy.InstanceStateStarting,
		},
		{
			name: "row 2 first deploy operation in flight before the candidate is admitted",
			projection: withInstance(func(p *instanceProjection) {
				p.Control.ServingRevisionID = nil
				p.Runner = nil
				p.ActiveOperation = &DeploymentOperation{
					Type:   DeploymentOperationTypeDeploy,
					Status: DeploymentOperationStatusProcessing,
				}
			}),
			want: appdeploy.InstanceStateStarting,
		},
		{
			name: "row 3 retired revision still served by a lagging runner",
			projection: withInstance(func(p *instanceProjection) {
				p.Control.ServingRevisionID = nil
				p.Runner.AppliedAssignmentRevision = 3
				p.RetirementPending = true
			}),
			want: appdeploy.InstanceStateStopping,
		},
		{
			name: "row 4 retirement outlives the runner that already dropped the revision",
			projection: withInstance(func(p *instanceProjection) {
				p.Control.ServingRevisionID = nil
				p.RetirementPending = true
			}),
			want: appdeploy.InstanceStateUndeployed,
		},
		{
			name: "row 4 pending retirement no runner ever reported",
			projection: withInstance(func(p *instanceProjection) {
				p.Control.ServingRevisionID = nil
				p.Runner = nil
				p.RetirementPending = true
			}),
			want: appdeploy.InstanceStateUndeployed,
		},
		{
			name: "row 2 active deploy wins over pending retirement",
			projection: withInstance(func(p *instanceProjection) {
				p.Control.ServingRevisionID = nil
				p.Control.CandidateRevisionID = new(uuid.New())
				p.CandidateAction = deploymentActionDeploy
				p.Runner = nil
				p.RetirementPending = true
			}),
			want: appdeploy.InstanceStateStarting,
		},
		{
			name: "row 4 nothing serving and nothing in flight",
			projection: withInstance(func(p *instanceProjection) {
				p.Control.ServingRevisionID = nil
				p.Runner = nil
			}),
			want: appdeploy.InstanceStateUndeployed,
		},
		{
			name: "row 10 serving revision wins over pending retirement",
			projection: withInstance(func(p *instanceProjection) {
				p.RetirementPending = true
			}),
			want: appdeploy.InstanceStateRunning,
		},
		{
			name: "row 4 a settled operation is not in flight",
			projection: withInstance(func(p *instanceProjection) {
				p.Control.ServingRevisionID = nil
				p.Runner = nil
				p.ActiveOperation = &DeploymentOperation{
					Type:   DeploymentOperationTypeDeploy,
					Status: DeploymentOperationStatusFailed,
				}
			}),
			want: appdeploy.InstanceStateUndeployed,
		},
		{
			name: "row 4 no runner has ever reported",
			projection: withInstance(func(p *instanceProjection) {
				p.Runner = nil
			}),
			want: appdeploy.InstanceStateUnknown,
		},
		{
			name: "row 4 runner registered but never reconciled",
			projection: withInstance(func(p *instanceProjection) {
				p.Runner.LastReconcileAt = nil
			}),
			want: appdeploy.InstanceStateUnknown,
		},
		{
			name: "row 4 observation past the stale threshold",
			projection: withInstance(func(p *instanceProjection) {
				p.Runner.LastReconcileAt = instanceAgo(151 * time.Second)
			}),
			want: appdeploy.InstanceStateUnknown,
		},
		{
			name: "row 4 observation exactly at the stale threshold is still fresh",
			projection: withInstance(func(p *instanceProjection) {
				p.Runner.LastReconcileAt = instanceAgo(150 * time.Second)
			}),
			want: appdeploy.InstanceStateRunning,
		},
		{
			name: "row 4 wins over a failed serving report",
			projection: withInstance(func(p *instanceProjection) {
				p.Runner.LastReconcileAt = instanceAgo(151 * time.Second)
				p.ServingReport = &runnerServingObservation{Residency: RevisionResidencyFailed}
			}),
			want: appdeploy.InstanceStateUnknown,
		},
		{
			name: "row 5 the runner reports the serving revision failed",
			projection: withInstance(func(p *instanceProjection) {
				p.ServingReport = &runnerServingObservation{Residency: RevisionResidencyFailed}
			}),
			want: appdeploy.InstanceStateError,
		},
		{
			name: "row 5 a resident report recovers from a failed one",
			projection: withInstance(func(p *instanceProjection) {
				p.ServingReport = &runnerServingObservation{Residency: RevisionResidencyResident}
			}),
			want: appdeploy.InstanceStateRunning,
		},
		{
			name: "row 5b the runner reports the serving revision still loading",
			projection: withInstance(func(p *instanceProjection) {
				p.ServingReport = &runnerServingObservation{Residency: RevisionResidencyLoading}
			}),
			want: appdeploy.InstanceStateStarting,
		},
		{
			name: "row 5 an absent report falls through to the lag rows",
			projection: withInstance(func(p *instanceProjection) {
				p.Runner.AppliedAssignmentRevision = 3
				p.ServingFinalizedAt = instanceAgo(121 * time.Second)
			}),
			want: appdeploy.InstanceStateStarting,
		},
		{
			name: "row 6 applied regressed within the reload grace",
			projection: withInstance(func(p *instanceProjection) {
				p.Runner.AppliedAssignmentRevision = 0
				p.Runner.AppliedRegressedAt = instanceAgo(119 * time.Second)
			}),
			want: appdeploy.InstanceStateStarting,
		},
		{
			name: "row 6 applied regressed exactly at the reload grace",
			projection: withInstance(func(p *instanceProjection) {
				p.Runner.AppliedAssignmentRevision = 0
				p.Runner.AppliedRegressedAt = instanceAgo(120 * time.Second)
			}),
			want: appdeploy.InstanceStateStarting,
		},
		{
			name: "row 6 a caught-up runner past the reload grace is running again",
			projection: withInstance(func(p *instanceProjection) {
				p.Runner.AppliedRegressedAt = instanceAgo(121 * time.Second)
			}),
			want: appdeploy.InstanceStateRunning,
		},
		{
			name: "row 7 applied lags inside the acknowledgement grace",
			projection: withInstance(func(p *instanceProjection) {
				p.Runner.AppliedAssignmentRevision = 3
				p.ServingFinalizedAt = instanceAgo(119 * time.Second)
			}),
			want: appdeploy.InstanceStateRunning,
		},
		{
			name: "row 7 applied lags exactly at the acknowledgement grace",
			projection: withInstance(func(p *instanceProjection) {
				p.Runner.AppliedAssignmentRevision = 3
				p.ServingFinalizedAt = instanceAgo(120 * time.Second)
			}),
			want: appdeploy.InstanceStateRunning,
		},
		{
			name: "row 8 applied lags past the acknowledgement grace",
			projection: withInstance(func(p *instanceProjection) {
				p.Runner.AppliedAssignmentRevision = 3
				p.ServingFinalizedAt = instanceAgo(121 * time.Second)
			}),
			want: appdeploy.InstanceStateStarting,
		},
		{
			name: "row 8 applied lags on a serving revision that was never finalized",
			projection: withInstance(func(p *instanceProjection) {
				p.Runner.AppliedAssignmentRevision = 3
				p.ServingFinalizedAt = nil
			}),
			want: appdeploy.InstanceStateStarting,
		},
		{
			name:       "row 9 the runner acknowledged the serving assignment revision",
			projection: servingInstance(),
			want:       appdeploy.InstanceStateRunning,
		},
		{
			name: "row 9 an applied revision ahead of serving still counts as served",
			projection: withInstance(func(p *instanceProjection) {
				p.Runner.AppliedAssignmentRevision = 9
			}),
			want: appdeploy.InstanceStateRunning,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, test.want, test.projection.state())
		})
	}
}

// P-B: a version change is a reachability non-event. The candidate is prepared
// while the old revision keeps serving, and the acknowledgement grace covers the
// window where the runner has cut over but has not said so yet, so the console
// reads RUNNING at every point of an upgrade.
func TestInstanceStateStaysRunningAcrossAnUpgrade(t *testing.T) {
	preparing := withInstance(func(p *instanceProjection) {
		p.Control.CandidateRevisionID = new(uuid.New())
		p.CandidateAction = deploymentActionDeploy
	})
	require.Equal(t, appdeploy.InstanceStateRunning, preparing.state())

	justCutOver := withInstance(func(p *instanceProjection) {
		p.ServingAssignmentRevision = 5
		p.ServingFinalizedAt = new(instanceNow)
	})
	require.Equal(t, appdeploy.InstanceStateRunning, justCutOver.state())

	acknowledged := withInstance(func(p *instanceProjection) {
		p.ServingAssignmentRevision = 5
		p.ServingFinalizedAt = new(instanceNow)
		p.Runner.AppliedAssignmentRevision = 5
	})
	require.Equal(t, appdeploy.InstanceStateRunning, acknowledged.state())
}

func TestInstanceStateGoesUnknownWhenTheRunnerFallsSilent(t *testing.T) {
	projection := servingInstance()
	require.Equal(t, appdeploy.InstanceStateRunning, projection.state())

	projection.Now = instanceNow.Add(140 * time.Second)
	require.Equal(t, appdeploy.InstanceStateRunning, projection.state())

	projection.Now = instanceNow.Add(141 * time.Second)
	require.Equal(t, appdeploy.InstanceStateUnknown, projection.state())
}

// A runner restart shows the whole recovery: the applied revision drops back to
// zero and the reload window reports STARTING, and once the reload finishes the
// deployment is running again without the console ever having claimed it was.
func TestInstanceStateReportsTheReloadWindowAfterARunnerRestart(t *testing.T) {
	restarted := withInstance(func(p *instanceProjection) {
		p.Runner.AppliedAssignmentRevision = 0
		p.Runner.AppliedRegressedAt = new(instanceNow)
	})
	require.Equal(t, appdeploy.InstanceStateStarting, restarted.state())

	restarted.Now = instanceNow.Add(60 * time.Second)
	restarted.Runner.LastReconcileAt = new(restarted.Now)
	require.Equal(t, appdeploy.InstanceStateStarting, restarted.state())

	reloaded := restarted
	reloaded.Runner = &runnerObservation{
		LastReconcileAt:           new(reloaded.Now),
		AppliedAssignmentRevision: 4,
	}
	require.Equal(t, appdeploy.InstanceStateRunning, reloaded.state())
}

func TestInstanceStateThresholdsFallBackToTheirDefaults(t *testing.T) {
	require.Equal(t, DefaultInstanceStateThresholds(), InstanceStateThresholds{}.withDefaults())

	projection := servingInstance()
	projection.Thresholds = InstanceStateThresholds{}
	projection.Runner.LastReconcileAt = instanceAgo(149 * time.Second)
	require.Equal(t, appdeploy.InstanceStateRunning, projection.state())

	projection.Runner.LastReconcileAt = instanceAgo(151 * time.Second)
	require.Equal(t, appdeploy.InstanceStateUnknown, projection.state())
}
