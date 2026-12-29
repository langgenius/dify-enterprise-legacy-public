package biz

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

var (
	classifyNow        = time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	classifyStaleAfter = 10 * time.Minute
)

func classifyControl(serving, candidate *uuid.UUID, admission AdmissionState, generation int64) DeploymentControlState {
	return DeploymentControlState{
		ServingRevisionID:   serving,
		CandidateRevisionID: candidate,
		Admission:           admission,
		Generation:          generation,
	}
}

func classifyDeployRevision(id, operationID uuid.UUID, status appdeploy.RevisionStatus) *DeploymentRevision {
	return &DeploymentRevision{
		ID:          id,
		OperationID: operationID,
		Status:      status,
		Target: &DeploymentTarget{
			ArtifactID:      uuid.New(),
			SourceVersionID: uuid.New(),
			Kind:            appdeploy.KindWorkflow,
		},
	}
}

func classifyUndeployRevision(id, operationID uuid.UUID, status appdeploy.RevisionStatus) *DeploymentRevision {
	return &DeploymentRevision{ID: id, OperationID: operationID, Status: status}
}

func classifyOperation(id uuid.UUID, status DeploymentOperationStatus, requestedAt time.Time, startedAt *time.Time) *DeploymentOperation {
	return &DeploymentOperation{
		ID:          id,
		Status:      status,
		RequestedAt: requestedAt,
		StartedAt:   startedAt,
	}
}

func classifyTimeAgo(ago time.Duration) *time.Time {
	at := classifyNow.Add(-ago)
	return &at
}

func TestClassifyRecovery(t *testing.T) {
	servingID := uuid.New()
	candidateID := uuid.New()
	operationID := uuid.New()
	deploying := classifyOperation(operationID, DeploymentOperationStatusDeploying, classifyNow.Add(-time.Minute), classifyTimeAgo(time.Minute))

	tests := []struct {
		name     string
		snapshot LifecycleSnapshot
		want     RecoveryDecision
	}{
		{
			name:     "R1_IdleAtRestAlreadyDone",
			snapshot: LifecycleSnapshot{Control: classifyControl(&servingID, nil, AdmissionStateOpen, 4)},
			want:     RecoveryDecision{Disposition: LifecycleDispositionAlreadyDone},
		},
		{
			name: "R1_IdleFreshProcessingRetryLater",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(nil, nil, AdmissionStateOpen, 0),
				Operation: classifyOperation(operationID, DeploymentOperationStatusProcessing, classifyNow.Add(-time.Minute), nil),
			},
			want: RecoveryDecision{Disposition: LifecycleDispositionRetryLater},
		},
		{
			name: "R9_IdleStaleProcessingRepairsOperation",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(nil, nil, AdmissionStateOpen, 0),
				Operation: classifyOperation(operationID, DeploymentOperationStatusProcessing, classifyNow.Add(-classifyStaleAfter), nil),
			},
			want: RecoveryDecision{Action: RecoveryActionRepairOperation, Disposition: LifecycleDispositionChanged},
		},
		{
			name: "IdleActiveDeployingInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, nil, AdmissionStateOpen, 4),
				Operation: deploying,
			},
			want: RecoveryDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "R2_PreparingFreshWaitsRunner",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusPreparing),
				Operation: classifyOperation(operationID, DeploymentOperationStatusDeploying, classifyNow.Add(-9*time.Minute), classifyTimeAgo(9*time.Minute)),
			},
			want: RecoveryDecision{Action: RecoveryActionWaitRunner, Disposition: LifecycleDispositionRetryLater},
		},
		{
			name: "R2_PreparingStaleFailsTimedOut",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusPreparing),
				Operation: classifyOperation(operationID, DeploymentOperationStatusDeploying, classifyNow.Add(-11*time.Minute), classifyTimeAgo(11*time.Minute)),
			},
			want: RecoveryDecision{Action: RecoveryActionFailTimedOut, Disposition: LifecycleDispositionChanged},
		},
		{
			name: "R2_PreparingWithoutStartWaitsRunner",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusPreparing),
				Operation: classifyOperation(operationID, DeploymentOperationStatusDeploying, classifyNow.Add(-time.Hour), nil),
			},
			want: RecoveryDecision{Action: RecoveryActionWaitRunner, Disposition: LifecycleDispositionRetryLater},
		},
		{
			name: "R3_ReadyOpenAdvancesCutover",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
				Operation: deploying,
			},
			want: RecoveryDecision{Action: RecoveryActionAdvanceCutover, Disposition: LifecycleDispositionChanged},
		},
		{
			name: "R4_ReadyClosedAdvancesCutover",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateClosed, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
				Operation: deploying,
			},
			want: RecoveryDecision{Action: RecoveryActionAdvanceCutover, Disposition: LifecycleDispositionChanged},
		},
		{
			name:     "R5_ClosedWithoutCandidateInconsistent",
			snapshot: LifecycleSnapshot{Control: classifyControl(&servingID, nil, AdmissionStateClosed, 4)},
			want:     RecoveryDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "R6_FailedOpenCandidateInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusFailed),
				Operation: deploying,
			},
			want: RecoveryDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "R6_FailedClosedCandidateInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateClosed, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusFailed),
				Operation: deploying,
			},
			want: RecoveryDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "R7_AppliedUndeployWithoutServingAlreadyDone",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(nil, &candidateID, AdmissionStateClosed, 6),
				Candidate: classifyUndeployRevision(candidateID, operationID, appdeploy.RevisionStatusApplied),
			},
			want: RecoveryDecision{Disposition: LifecycleDispositionAlreadyDone},
		},
		{
			name: "R7_AppliedDeployCandidateInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 6),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusApplied),
			},
			want: RecoveryDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "R8_PreparingClosedInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateClosed, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusPreparing),
				Operation: deploying,
			},
			want: RecoveryDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "DanglingCandidateInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 5),
				Operation: deploying,
			},
			want: RecoveryDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "CandidateRowMismatchInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 5),
				Candidate: classifyDeployRevision(uuid.New(), operationID, appdeploy.RevisionStatusReady),
				Operation: deploying,
			},
			want: RecoveryDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "ReadyWithoutOperationInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
			},
			want: RecoveryDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "ReadyProcessingOperationInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
				Operation: classifyOperation(operationID, DeploymentOperationStatusProcessing, classifyNow.Add(-time.Minute), nil),
			},
			want: RecoveryDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "ReadyTerminalOperationInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
				Operation: classifyOperation(operationID, DeploymentOperationStatusSucceeded, classifyNow.Add(-time.Minute), classifyTimeAgo(time.Minute)),
			},
			want: RecoveryDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "UndeployReadyWithoutServingInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(nil, &candidateID, AdmissionStateOpen, 5),
				Candidate: classifyUndeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
				Operation: deploying,
			},
			want: RecoveryDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "UndeployPreparingInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 5),
				Candidate: classifyUndeployRevision(candidateID, operationID, appdeploy.RevisionStatusPreparing),
				Operation: deploying,
			},
			want: RecoveryDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "OverlappingRolesInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&candidateID, &candidateID, AdmissionStateOpen, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
				Operation: deploying,
			},
			want: RecoveryDecision{Disposition: LifecycleDispositionInconsistent},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, test.want, ClassifyRecovery(test.snapshot, classifyNow, classifyStaleAfter))
		})
	}
}

func TestClassifyCutoverFromSnapshot(t *testing.T) {
	servingID := uuid.New()
	candidateID := uuid.New()
	operationID := uuid.New()
	deploying := classifyOperation(operationID, DeploymentOperationStatusDeploying, classifyNow.Add(-time.Minute), classifyTimeAgo(time.Minute))

	tests := []struct {
		name     string
		snapshot LifecycleSnapshot
		want     CutoverDecision
	}{
		{
			name: "R3_ReadyOpenStartsAtClose",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
				Operation: deploying,
			},
			want: CutoverDecision{Action: CutoverActionCloseAdmission, Disposition: LifecycleDispositionChanged},
		},
		{
			name: "R4_ReadyClosedRedoesFenceApply",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateClosed, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
				Operation: deploying,
			},
			want: CutoverDecision{Action: CutoverActionFenceAndApply, Disposition: LifecycleDispositionChanged},
		},
		{
			name: "R4_UndeployReadyClosedRedoesFenceApply",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateClosed, 5),
				Candidate: classifyUndeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
				Operation: deploying,
			},
			want: CutoverDecision{Action: CutoverActionFenceAndApply, Disposition: LifecycleDispositionChanged},
		},
		{
			name:     "AppliedIdleAlreadyDone",
			snapshot: LifecycleSnapshot{Control: classifyControl(&candidateID, nil, AdmissionStateOpen, 6)},
			want:     CutoverDecision{Disposition: LifecycleDispositionAlreadyDone},
		},
		{
			name: "IdleWithProcessingOperationAlreadyDone",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, nil, AdmissionStateOpen, 6),
				Operation: classifyOperation(operationID, DeploymentOperationStatusProcessing, classifyNow.Add(-time.Minute), nil),
			},
			want: CutoverDecision{Disposition: LifecycleDispositionAlreadyDone},
		},
		{
			name: "PreparingOpenRejected",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusPreparing),
				Operation: deploying,
			},
			want: CutoverDecision{Disposition: LifecycleDispositionRejected},
		},
		{
			name: "R8_PreparingClosedInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateClosed, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusPreparing),
				Operation: deploying,
			},
			want: CutoverDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "R6_FailedCandidateInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateClosed, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusFailed),
				Operation: deploying,
			},
			want: CutoverDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "R7_AppliedUndeployWithoutServingAlreadyDone",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(nil, &candidateID, AdmissionStateClosed, 6),
				Candidate: classifyUndeployRevision(candidateID, operationID, appdeploy.RevisionStatusApplied),
			},
			want: CutoverDecision{Disposition: LifecycleDispositionAlreadyDone},
		},
		{
			name: "R7_AppliedDeployCandidateInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateClosed, 6),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusApplied),
			},
			want: CutoverDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name:     "R5_ClosedWithoutCandidateInconsistent",
			snapshot: LifecycleSnapshot{Control: classifyControl(&servingID, nil, AdmissionStateClosed, 4)},
			want:     CutoverDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "DanglingCandidateInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateClosed, 5),
				Operation: deploying,
			},
			want: CutoverDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "ReadyWithoutOperationInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateClosed, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
			},
			want: CutoverDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "ReadyProcessingOperationInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateClosed, 5),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
				Operation: classifyOperation(operationID, DeploymentOperationStatusProcessing, classifyNow.Add(-time.Minute), nil),
			},
			want: CutoverDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "UndeployReadyWithoutServingInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(nil, &candidateID, AdmissionStateClosed, 5),
				Candidate: classifyUndeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
				Operation: deploying,
			},
			want: CutoverDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "UndeployPreparingInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 5),
				Candidate: classifyUndeployRevision(candidateID, operationID, appdeploy.RevisionStatusPreparing),
				Operation: deploying,
			},
			want: CutoverDecision{Disposition: LifecycleDispositionInconsistent},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, test.want, ClassifyCutover(test.snapshot))
		})
	}
}

func TestAppliedCandidateClassification(t *testing.T) {
	candidateID, servingID, operationID := uuid.New(), uuid.New(), uuid.New()
	tests := []struct {
		name     string
		serving  *uuid.UUID
		undeploy bool
		want     LifecycleDisposition
	}{
		{"deploy without serving", nil, false, LifecycleDispositionInconsistent},
		{"deploy with another serving", &servingID, false, LifecycleDispositionInconsistent},
		{"deploy sharing serving role", &candidateID, false, LifecycleDispositionInconsistent},
		{"undeploy without serving", nil, true, LifecycleDispositionAlreadyDone},
		{"undeploy with serving", &servingID, true, LifecycleDispositionInconsistent},
		{"undeploy sharing serving role", &candidateID, true, LifecycleDispositionInconsistent},
	}
	for _, test := range tests {
		for _, admission := range []AdmissionState{AdmissionStateOpen, AdmissionStateClosed} {
			t.Run(test.name+"/"+string(admission), func(t *testing.T) {
				candidate := classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusApplied)
				if test.undeploy {
					candidate = classifyUndeployRevision(candidateID, operationID, appdeploy.RevisionStatusApplied)
				}
				snapshot := LifecycleSnapshot{
					Control:   classifyControl(test.serving, &candidateID, admission, 6),
					Candidate: candidate,
				}
				require.Equal(t, CutoverDecision{Disposition: test.want}, ClassifyCutover(snapshot))
				require.Equal(t, RecoveryDecision{Disposition: test.want}, ClassifyRecovery(snapshot, classifyNow, classifyStaleAfter))
			})
		}
	}
}

func TestClassifyPreparationReport(t *testing.T) {
	servingID := uuid.New()
	candidateID := uuid.New()
	operationID := uuid.New()
	deploying := classifyOperation(operationID, DeploymentOperationStatusDeploying, classifyNow.Add(-time.Minute), classifyTimeAgo(time.Minute))
	failureKind := appdeploy.PreparationFailureInternal

	report := func(revisionID uuid.UUID, generation int64, failed bool) PreparationReceipt {
		result := PreparationReceipt{RevisionID: revisionID, AssignmentGeneration: generation}
		if failed {
			result.Failure = &failureKind
		}
		return result
	}

	tests := []struct {
		name     string
		snapshot LifecycleSnapshot
		report   PreparationReceipt
		want     PreparationDecision
	}{
		{
			name: "StaleGenerationIgnored",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 6),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusPreparing),
				Operation: deploying,
			},
			report: report(candidateID, 5, false),
			want:   PreparationDecision{Disposition: LifecycleDispositionIgnoredStale},
		},
		{
			name: "FutureGenerationIgnored",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 6),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusPreparing),
				Operation: deploying,
			},
			report: report(candidateID, 7, false),
			want:   PreparationDecision{Disposition: LifecycleDispositionIgnoredStale},
		},
		{
			name:     "SameGenerationWithoutCandidateIgnored",
			snapshot: LifecycleSnapshot{Control: classifyControl(&servingID, nil, AdmissionStateOpen, 6)},
			report:   report(candidateID, 6, false),
			want:     PreparationDecision{Disposition: LifecycleDispositionIgnoredStale},
		},
		{
			name: "CandidateRoleMismatchIgnored",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 6),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusPreparing),
				Operation: deploying,
			},
			report: report(uuid.New(), 6, false),
			want:   PreparationDecision{Disposition: LifecycleDispositionIgnoredStale},
		},
		{
			name: "PreparingSuccessMarksReady",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 6),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusPreparing),
				Operation: deploying,
			},
			report: report(candidateID, 6, false),
			want:   PreparationDecision{Action: PreparationActionMarkReady, Disposition: LifecycleDispositionChanged},
		},
		{
			name: "PreparingFailureFailsCandidate",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 6),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusPreparing),
				Operation: deploying,
			},
			report: report(candidateID, 6, true),
			want:   PreparationDecision{Action: PreparationActionFailCandidate, Disposition: LifecycleDispositionChanged},
		},
		{
			name: "ReadySuccessAdvancesCutoverAlreadyDone",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 6),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
				Operation: deploying,
			},
			report: report(candidateID, 6, false),
			want:   PreparationDecision{Action: PreparationActionAdvanceCutover, Disposition: LifecycleDispositionAlreadyDone},
		},
		{
			name: "ReadyFailureFailsCandidate",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 6),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
				Operation: deploying,
			},
			report: report(candidateID, 6, true),
			want:   PreparationDecision{Action: PreparationActionFailCandidate, Disposition: LifecycleDispositionChanged},
		},
		{
			name: "AppliedCandidateInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 6),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusApplied),
				Operation: deploying,
			},
			report: report(candidateID, 6, false),
			want:   PreparationDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "FailedCandidateInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 6),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusFailed),
				Operation: deploying,
			},
			report: report(candidateID, 6, true),
			want:   PreparationDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "DanglingCandidateInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 6),
				Operation: deploying,
			},
			report: report(candidateID, 6, false),
			want:   PreparationDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "ProcessingOperationInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 6),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusPreparing),
				Operation: classifyOperation(operationID, DeploymentOperationStatusProcessing, classifyNow.Add(-time.Minute), nil),
			},
			report: report(candidateID, 6, false),
			want:   PreparationDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "MissingOperationInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 6),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusPreparing),
			},
			report: report(candidateID, 6, false),
			want:   PreparationDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "TerminalOperationInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 6),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
				Operation: classifyOperation(operationID, DeploymentOperationStatusSucceeded, classifyNow.Add(-time.Minute), classifyTimeAgo(time.Minute)),
			},
			report: report(candidateID, 6, false),
			want:   PreparationDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "UndeployPreparingInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&servingID, &candidateID, AdmissionStateOpen, 6),
				Candidate: classifyUndeployRevision(candidateID, operationID, appdeploy.RevisionStatusPreparing),
				Operation: deploying,
			},
			report: report(candidateID, 6, false),
			want:   PreparationDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "OverlappingRolesInconsistent",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&candidateID, &candidateID, AdmissionStateOpen, 6),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
				Operation: deploying,
			},
			report: report(candidateID, 6, false),
			want:   PreparationDecision{Disposition: LifecycleDispositionInconsistent},
		},
		{
			name: "StaleGenerationOnInvalidStateIgnored",
			snapshot: LifecycleSnapshot{
				Control:   classifyControl(&candidateID, &candidateID, AdmissionStateOpen, 6),
				Candidate: classifyDeployRevision(candidateID, operationID, appdeploy.RevisionStatusReady),
				Operation: deploying,
			},
			report: report(candidateID, 5, false),
			want:   PreparationDecision{Disposition: LifecycleDispositionIgnoredStale},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, test.want, ClassifyPreparationReport(test.snapshot, test.report))
		})
	}
}
