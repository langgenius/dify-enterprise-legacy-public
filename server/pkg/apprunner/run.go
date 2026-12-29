package apprunner

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
)

var errRunStopped = errors.New("run was stopped")
var errRevisionRetired = errors.New("revision was retired")

func (r *Runner) RunWorkflow(
	ctx context.Context,
	target WorkflowTarget,
	req WorkflowRunRequest,
) (session *RunSession, err error) {
	if err := req.Attribution.validate(req.UserID); err != nil {
		return nil, newRunError(RunFailureInvalidRequest, "workflow run identity is invalid", err)
	}
	startedAt := time.Now()
	if req.ResponseMode != ResponseModeBlocking && req.ResponseMode != ResponseModeStreaming {
		return nil, newRunError(RunFailureInvalidRequest, "response_mode must be streaming or blocking", nil)
	}
	taskID := req.TaskID
	if taskID == "" {
		return nil, newRunError(RunFailureInvalidRequest, "task id is required", nil)
	}
	// No policy means no reconcile has ever succeeded, so nothing bounds a run yet.
	runtimePolicy := r.runtimePolicy.Load()
	if runtimePolicy == nil {
		return nil, r.runtimeFailure(
			RunFailureServiceNotReady,
			"runtime policy is unavailable",
			target,
			FailureStageReconcile,
			nil,
		)
	}
	// The workflow record and the conversation turn outlive the client that asked for the run.
	settleCtx := context.WithoutCancel(ctx)
	runCtx, runCancel := context.WithCancelCause(ctx)
	lease, err := r.registry.OpenRun(target, taskID, runCancel)
	if err != nil {
		runCancel(err)
		return nil, r.openRunError(target, err)
	}
	// Until the finalizer takes over, this frame owns the lease and, once BeginRun
	// opened one, the chat message. Close also cancels runCtx, so nothing may run
	// it after the hand-off. The span covers the whole run: the finalizer ends it,
	// not this call.
	var admission runAdmission
	handedOff := false
	defer func() {
		if handedOff {
			return
		}
		r.abandonChatTurn(settleCtx, target, admission, runFailureMessage(err))
		lease.Close()
	}()
	prepared := lease.prepared
	// The revision's kind decides which route may reach it; the control plane
	// enforces the same rule against its own record of the revision.
	if (prepared.Kind == appdeploy.KindChatflow) != (req.Chat != nil) {
		return nil, newRunError(RunFailureInvalidRequest, "run route does not match the deployed app mode", nil)
	}
	admission, err = r.admitRun(runCtx, lease.target, prepared, req, runtimePolicy.WorkflowMaxExecutionTime)
	if err != nil {
		return nil, err
	}
	secrets, err := r.runSecrets.admit(lease.target.RevisionID, time.Now())
	if err != nil {
		message := "run secrets are unavailable"
		if errors.Is(err, errRunSecretsExpired) {
			message = "run secrets have expired"
		}
		return nil, r.runtimeFailure(RunFailureServiceNotReady, message, target, FailureStageSecretPrepare, err)
	}

	runCtx, span := r.startRuntimeSpan(runCtx, "apprunner.RunWorkflow",
		trace.WithAttributes(
			attribute.String("apprunner.deployment_id", lease.target.DeploymentID),
			attribute.String("apprunner.revision_id", lease.target.RevisionID),
			attribute.String("dify.workflow.id", prepared.SourceVersionID),
			attribute.String("response_mode", req.ResponseMode),
			attribute.String("dify.trace_id", req.TraceID),
		),
	)

	workflowRunID := uuid.NewString()
	stream, err := r.workers.Submit(runCtx, worker.RunTask{
		RequestID:         worker.NewTransportID("req"),
		TaskID:            taskID,
		WorkflowRunID:     workflowRunID,
		WorkflowID:        prepared.SourceVersionID,
		RevisionID:        lease.target.RevisionID,
		AppID:             lease.target.AppID,
		ResponseMode:      req.ResponseMode,
		TraceID:           req.TraceID,
		TraceSessionID:    req.TraceSessionID,
		UserID:            req.UserID,
		UserFrom:          req.Attribution.userFrom,
		InvokeFrom:        req.Attribution.invokeFrom,
		RequestStartedAt:  startedAt,
		IncludeContent:    r.includeContent(),
		Payload:           worker.Payload{Inputs: req.Inputs, Files: admission.sysFiles},
		FileContext:       admission.fileContext,
		Chat:              admission.chat,
		RunSecrets:        secrets,
		MaxExecutionTime:  runtimePolicy.WorkflowMaxExecutionTime,
		MaxExecutionSteps: runtimePolicy.WorkflowMaxExecutionSteps,
	})
	if err != nil {
		submitErr := r.submitError(target, err)
		span.RecordError(submitErr)
		span.SetStatus(codes.Error, "workflow submit failed")
		span.End()
		return nil, submitErr
	}
	session = newRunSession(workflowRunID, runCancel)
	handedOff = true
	go r.finalizeRun(runCtx, settleCtx, session, adaptRunStream(stream), lease, span, admittedRun{
		target:          target,
		req:             req,
		chat:            admission.chat,
		fileContext:     admission.fileContext,
		appName:         prepared.AppName,
		workspaceName:   prepared.WorkspaceName,
		workflowID:      prepared.SourceVersionID,
		workflowVersion: prepared.SourceVersion,
		startedAt:       startedAt,
	})
	return session, nil
}

func (r *Runner) openRunError(target WorkflowTarget, err error) error {
	switch {
	case errors.Is(err, errRevisionNotAssigned):
		return r.runtimeFailure(RunFailureServiceNotReady, "revision is not assigned to this runner", target, FailureStageReconcile, err)
	case errors.Is(err, errDeploymentCoordinatesMismatch):
		return newRunError(RunFailureInvalidRequest, "runtime route identity does not match loaded revision", err)
	case errors.Is(err, errTaskAlreadyRunning):
		return newRunError(RunFailureInvalidRequest, "task is already running", err)
	case errors.Is(err, errRunCanceled):
		return newRunError(RunFailureRequestCanceled, "task was canceled before it started", err)
	default:
		return r.runtimeFailure(RunFailureServiceNotReady, "revision is not serving", target, FailureStageGraphonLoad, err)
	}
}

func (r *Runner) submitError(target WorkflowTarget, err error) error {
	if errors.Is(err, worker.ErrQueueFull) {
		return r.runtimeFailure(RunFailureQueueFull, "worker queue is full", target, FailureStageWorkflowExecute, err)
	}
	return r.runtimeFailure(RunFailureServiceNotReady, "workflow submission failed", target, FailureStageWorkflowExecute, err)
}

func runFailureMessage(err error) string {
	var runErr *RunError
	if errors.As(err, &runErr) {
		return runErr.Failure.Message
	}
	return DifyInternalErrorMessage
}

func (r *Runner) CancelWorkflow(target WorkflowTarget, taskID string) error {
	err := r.registry.CancelRun(target, taskID)
	switch {
	case errors.Is(err, errRevisionNotAssigned):
		return r.runtimeFailure(RunFailureServiceNotReady, "task revision is not assigned to this runner", target, FailureStageReconcile, err)
	case errors.Is(err, errDeploymentCoordinatesMismatch):
		return newRunError(RunFailureInvalidRequest, "runtime route identity does not match task identity", err)
	case err != nil:
		return r.runtimeFailure(RunFailureServiceNotReady, "task cancellation failed", target, FailureStageWorkflowExecute, err)
	default:
		return nil
	}
}

type admittedRun struct {
	target          WorkflowTarget
	req             WorkflowRunRequest
	chat            *worker.ChatTurn
	fileContext     *worker.RunFiles
	appName         string
	workspaceName   string
	workflowID      string
	workflowVersion string
	startedAt       time.Time
	canceledBy      error
}

// finalizeRun keeps the closing order whatever the client does: record and turn settle
// before the lease is released and the terminal shows, and no step waits on a reader.
func (r *Runner) finalizeRun(
	ctx context.Context,
	settleCtx context.Context,
	session *RunSession,
	stream runStream,
	lease *runLease,
	span trace.Span,
	record admittedRun,
) {
	outcome := session.pump(ctx, stream, record.req.ResponseMode == ResponseModeStreaming)
	record.canceledBy = context.Cause(ctx)
	finishedAt := time.Now()
	r.emitRunTelemetry(settleCtx, record, runOutcome{
		Outcome:    outcome,
		CanceledBy: record.canceledBy,
		WorkflowID: record.workflowID,
		RunID:      session.workflowRunID,
		Elapsed:    finishedAt.Sub(record.startedAt),
		StartedAt:  record.startedAt,
		FinishedAt: finishedAt,
	})
	commitErr := r.commitChatTurn(settleCtx, record, outcome)
	lease.Close()
	span.End()
	terminal, terminalErr := newRunTerminal(outcome, record, commitErr, session.messageEnd)
	if errors.Is(record.canceledBy, errRevisionRetired) {
		terminalErr = nil
		terminal.Payload = nil
		terminal.Preceding = nil
		terminal.Failure = &RunFailure{
			Code:    RunFailureRequestCanceled,
			Message: "deployment changed; retry against the current deployment",
		}
	}
	session.finish(terminal, terminalErr)
}

func (r *Runner) startRuntimeSpan(
	ctx context.Context,
	name string,
	options ...trace.SpanStartOption,
) (context.Context, trace.Span) {
	if !r.RuntimeSignalsEnabled() {
		return ctx, trace.SpanFromContext(context.Background())
	}
	return otel.Tracer(tracerScope).Start(ctx, name, options...)
}
