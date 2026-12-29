package v1

import "fmt"

// Redact omits runner-controlled failure details from request logs.
func (x *ReconcileRequest) Redact() string {
	if x == nil {
		return "ReconcileRequest{}"
	}
	preparations := 0
	failures := 0
	for _, receipt := range x.GetReceipts() {
		if preparation := receipt.GetPreparation(); preparation != nil {
			preparations++
			if preparation.GetFailed() != nil {
				failures++
			}
		}
	}
	failedObservations := 0
	for _, observation := range x.GetObserved() {
		if observation.GetState() == AssignmentResidency_ASSIGNMENT_RESIDENCY_FAILED {
			failedObservations++
		}
	}
	return fmt.Sprintf(
		"ReconcileRequest{applied_assignment_revision:%d preparations:%d failures:%d observed:%d failed_observations:%d}",
		x.GetApplied().GetAssignmentRevision(),
		preparations,
		failures,
		len(x.GetObserved()),
		failedObservations,
	)
}
