package v1

import (
	"strings"
	"testing"
)

func TestReconcileRequestRedactOmitsFailureDetails(t *testing.T) {
	t.Parallel()

	req := &ReconcileRequest{
		Applied: &AppliedRunnerState{AssignmentRevision: 7},
		Receipts: []*RunnerReceipt{
			{
				Receipt: &RunnerReceipt_Preparation{
					Preparation: &PreparationReceipt{
						Outcome: &PreparationReceipt_Failed{
							Failed: &PreparationFailure{
								Kind: PreparationFailureKind_PREPARATION_FAILURE_KIND_RUNTIME_UNAVAILABLE,
							},
						},
					},
				},
			},
		},
		Observed: []*ServingObservation{
			{
				State:        AssignmentResidency_ASSIGNMENT_RESIDENCY_FAILED,
				FailureStage: "graphon_load",
				Message:      "secret material leaked into a log line",
			},
			{State: AssignmentResidency_ASSIGNMENT_RESIDENCY_RESIDENT},
		},
	}

	got := req.Redact()
	for _, shape := range []string{
		"applied_assignment_revision:7",
		"preparations:1",
		"failures:1",
		"observed:2",
		"failed_observations:1",
	} {
		if !strings.Contains(got, shape) {
			t.Fatalf("Redact() did not retain request shape %q: %s", shape, got)
		}
	}
	if strings.Contains(got, "secret material") {
		t.Fatalf("Redact() leaked the reported failure message: %s", got)
	}
}
