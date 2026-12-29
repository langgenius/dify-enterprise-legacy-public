package biz

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type DeploymentAssignment struct {
	TenantID          uuid.UUID
	AppID             uuid.UUID
	EnvironmentID     uuid.UUID
	DeploymentID      uuid.UUID
	ControlGeneration int64
	Serving           *RevisionAssignment
	Preparing         *RevisionAssignment
	Retirements       []RuntimeRetirement
}

type RevisionAssignment struct {
	RevisionID uuid.UUID
	Generation int64
}

type RuntimeRetirement struct {
	RetirementID         uuid.UUID
	RevisionID           uuid.UUID
	AssignmentGeneration int64
}

type DesiredAssignments struct {
	AssignmentRevision int64
	Deployments        []DeploymentAssignment
}

// ServingObservation is what a runner holds for one deployment's serving
// revision, the observation channel that closes the gap between "the receipt
// said loaded once" and "the revision is resident right now".
type ServingObservation struct {
	DeploymentID uuid.UUID
	RevisionID   uuid.UUID
	Residency    RevisionResidency
	FailureStage string
	Message      string
}

type RunnerReport struct {
	Applied  AppliedRunnerState
	Observed []ServingObservation
	Receipts RunnerReceiptBatch
}

type AppliedRunnerState struct {
	AssignmentRevision int64
	RuntimePolicy      *appdeploy.RuntimePolicy
}

type RunnerReceiptBatch struct {
	Preparations []PreparationReceipt
}

func (b RunnerReceiptBatch) Empty() bool {
	return len(b.Preparations) == 0
}

type ReconcileReply struct {
	ServerTime           time.Time
	ReceiptsAcknowledged bool
	RuntimePolicy        appdeploy.RuntimePolicy
	Desired              DesiredState
}

// DesiredState is what the control plane hands back down: either the
// assignments to hold or an order to drain. The unexported fields are the
// guard -- the two are alternatives, and only the constructors below build one.
type DesiredState struct {
	drain       bool
	assignments DesiredAssignments
}

func NewDesiredAssignments(assignments DesiredAssignments) DesiredState {
	return DesiredState{assignments: assignments}
}

func NewDesiredDrain() DesiredState {
	return DesiredState{drain: true}
}

func (s DesiredState) Drain() bool {
	return s.drain
}

func (s DesiredState) Assignments() (DesiredAssignments, bool) {
	return s.assignments, !s.drain
}

type RunnerControlUsecaseParams struct {
	Environments  EnvironmentRepo
	Deployments   DeploymentRepo
	Revisions     DeploymentRevisionRepo
	Retirements   RevisionRetirementRepo
	Runners       RunnerRepo
	Lifecycle     *DeploymentLifecycle
	Converge      EnvironmentConvergeRequester
	Logger        *slog.Logger
	RuntimePolicy appdeploy.RuntimePolicy
}

type RunnerControlUsecase struct {
	environments  EnvironmentRepo
	deployments   DeploymentRepo
	revisions     DeploymentRevisionRepo
	retirements   RevisionRetirementRepo
	runners       RunnerRepo
	lifecycle     *DeploymentLifecycle
	converge      EnvironmentConvergeRequester
	logger        *slog.Logger
	runtimePolicy appdeploy.RuntimePolicy
}

func NewRunnerControlUsecase(params RunnerControlUsecaseParams) *RunnerControlUsecase {
	return &RunnerControlUsecase{
		environments:  params.Environments,
		deployments:   params.Deployments,
		revisions:     params.Revisions,
		retirements:   params.Retirements,
		runners:       params.Runners,
		lifecycle:     params.Lifecycle,
		converge:      params.Converge,
		logger:        params.Logger,
		runtimePolicy: params.RuntimePolicy,
	}
}

func (uc *RunnerControlUsecase) Reconcile(
	ctx context.Context,
	scope RunnerScope,
	report RunnerReport,
) (ReconcileReply, error) {
	receiptsAcknowledged := appliesRuntimePolicy(report.Applied.RuntimePolicy, uc.runtimePolicy)
	environment, err := uc.environments.Get(ctx, scope.EnvironmentID)
	if err != nil {
		return ReconcileReply{}, err
	}
	if report.Applied.AssignmentRevision > environment.AssignmentRevision {
		return ReconcileReply{}, ErrAssignmentRevisionAhead
	}
	uc.tryRecordObservation(ctx, scope, report.Applied.AssignmentRevision)
	uc.tryRecordServingObservations(ctx, scope, report.Observed)
	if err := uc.proveEnvironmentReady(ctx, environment, report.Applied.AssignmentRevision, receiptsAcknowledged); err != nil {
		return ReconcileReply{}, err
	}

	if !environmentAcceptsRuntime(environment) {
		return ReconcileReply{
			ServerTime:           timeNow(),
			RuntimePolicy:        uc.runtimePolicy,
			ReceiptsAcknowledged: true,
			Desired:              NewDesiredDrain(),
		}, nil
	}

	if receiptsAcknowledged && !report.Receipts.Empty() {
		if err := uc.applyReceipts(ctx, scope, report.Receipts); err != nil {
			return ReconcileReply{}, err
		}
	}

	desired, err := uc.buildDesiredState(ctx, scope)
	if err != nil {
		return ReconcileReply{}, err
	}
	return ReconcileReply{
		ServerTime:           timeNow(),
		RuntimePolicy:        uc.runtimePolicy,
		ReceiptsAcknowledged: receiptsAcknowledged,
		Desired:              desired,
	}, nil
}

// A runner that predates the step limit reports none and falls back to its own
// step default. It still applies the policy's deadline, so it must not hold
// back receipts until it is upgraded.
func appliesRuntimePolicy(applied *appdeploy.RuntimePolicy, current appdeploy.RuntimePolicy) bool {
	if applied == nil {
		return false
	}
	reported := *applied
	if reported.WorkflowMaxExecutionSteps == 0 {
		reported.WorkflowMaxExecutionSteps = current.WorkflowMaxExecutionSteps
	}
	return reported == current
}

func (uc *RunnerControlUsecase) proveEnvironmentReady(
	ctx context.Context,
	environment *Environment,
	appliedAssignmentRevision int64,
	runtimePolicyAccepted bool,
) error {
	if environment.Status != appdeploy.EnvironmentStatusPending ||
		appliedAssignmentRevision <= 0 ||
		!runtimePolicyAccepted {
		return nil
	}
	if err := transitionEnvironment(
		ctx,
		uc.environments,
		environment,
		appdeploy.EnvironmentStatusReady,
		"AppRunner applied assignment revision",
		nil,
	); err != nil && !errors.Is(err, ErrEnvironmentConflict) {
		return err
	}
	latest, err := uc.environments.Get(ctx, environment.ID)
	if err != nil {
		return err
	}
	if latest.Status != appdeploy.EnvironmentStatusReady {
		return ErrEnvironmentConflict
	}
	return nil
}

func (uc *RunnerControlUsecase) tryRecordObservation(
	ctx context.Context,
	scope RunnerScope,
	appliedAssignmentRevision int64,
) {
	if err := uc.runners.RecordReconcile(ctx, RunnerObservation{
		RunnerID:                  scope.RunnerID,
		ReconciledAt:              timeNow(),
		AppliedAssignmentRevision: appliedAssignmentRevision,
	}); err != nil {
		uc.logger.WarnContext(ctx, "app runner reconcile observation was not recorded",
			"runner_id", scope.RunnerID,
			"environment_id", scope.EnvironmentID,
			"error", err)
	}
}

func (uc *RunnerControlUsecase) tryRecordServingObservations(
	ctx context.Context,
	scope RunnerScope,
	reports []ServingObservation,
) {
	accepted := reports
	if scope.Isolated() {
		accepted = make([]ServingObservation, 0, len(reports))
		for _, report := range reports {
			if report.DeploymentID == scope.DeploymentID {
				accepted = append(accepted, report)
			}
		}
	}
	if len(accepted) == 0 {
		return
	}
	if err := uc.deployments.RecordServingObservations(ctx, scope.EnvironmentID, timeNow(), accepted); err != nil {
		uc.logger.WarnContext(ctx, "app runner serving reports were not recorded",
			"runner_id", scope.RunnerID,
			"environment_id", scope.EnvironmentID,
			"error", err)
	}
}
