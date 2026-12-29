package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

var (
	// errLoadRejected marks a load_result the worker explicitly refused, as opposed
	// to a transport or timeout failure where the revision itself may be fine.
	errLoadRejected = errors.New("worker load rejected")

	// errCancelGraceTimeout: the cancel drain window elapsed without a terminal frame.
	// It classifies as transport and forces a restart, unlike a graceful cancel's ctx.Err().
	errCancelGraceTimeout = errors.New("cancel grace timeout")
)

type remoteTaskError struct {
	taskError TaskError
}

func (e *remoteTaskError) Error() string {
	if e.taskError.Error.Message != "" {
		return e.taskError.Error.Message
	}
	if e.taskError.Error.Code != "" {
		return e.taskError.Error.Code
	}
	return "worker returned task error"
}

func (p *pythonProcess) Ping(ctx context.Context) error {
	requestID := NewTransportID("ping")
	ch, deregister, err := p.call(ctx, frameEnvelope{Type: "ping", RequestID: requestID}, controlBuffer, nil)
	if err != nil {
		return err
	}
	defer deregister()
	select {
	case env, ok := <-ch:
		if !ok {
			return p.lastReaderErr()
		}
		if env.Type != "pong" {
			return fmt.Errorf("unexpected ping response %q", env.Type)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *pythonProcess) LoadRevision(ctx context.Context, loadedRevision LoadedRevision) error {
	requestID := NewTransportID("load")
	loadPlan := loadedRevision.LoadPlan
	if loadPlan.CredentialSlots == nil {
		loadPlan.CredentialSlots = []LoadCredentialSlot{}
	}
	if loadPlan.EnvVars == nil {
		loadPlan.EnvVars = []LoadEnv{}
	}
	if loadPlan.SecretEnvNames == nil {
		loadPlan.SecretEnvNames = []string{}
	}
	if loadPlan.TemplateSecretEnvNames == nil {
		loadPlan.TemplateSecretEnvNames = []TemplateSecretEnvName{}
	}
	data, err := json.Marshal(loadRevisionData{
		RevisionID:           loadedRevision.RevisionID,
		AppID:                loadedRevision.AppID,
		AppName:              loadedRevision.AppName,
		EnvironmentID:        loadedRevision.EnvironmentID,
		TenantID:             loadedRevision.TenantID,
		WorkspaceName:        loadedRevision.WorkspaceName,
		DeploymentID:         loadedRevision.DeploymentID,
		SourceVersionID:      loadedRevision.SourceVersionID,
		SourceVersion:        loadedRevision.SourceVersion,
		DSLPath:              loadedRevision.DSLPath,
		LoadPlan:             loadPlan,
		WorkflowTemplates:    loadedRevision.WorkflowTemplates,
		WorkflowToolBindings: workflowToolBindingRefs(loadedRevision.WorkflowToolBindings),
	})
	if err != nil {
		return loadTransportFailure(fmt.Errorf("%w: marshal load_revision: %w", errLocalFrame, err))
	}

	ch, deregister, err := p.call(ctx, frameEnvelope{Type: "load_revision", RequestID: requestID, Data: data}, controlBuffer, nil)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return loadTransportFailure(err)
	}
	defer deregister()
	select {
	case env, ok := <-ch:
		if !ok {
			return NewLoadFailure(appdeploy.PreparationFailureRuntimeUnavailable, p.lastReaderErr())
		}
		return decodeLoadResult(env)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func decodeLoadResult(env frameEnvelope) error {
	switch env.Type {
	case "load_result":
		var lr loadResultData
		if err := json.Unmarshal(env.Data, &lr); err != nil {
			return NewLoadFailure(appdeploy.PreparationFailureInternal, fmt.Errorf("decode load_result: %w", err))
		}
		if lr.Success == nil {
			return NewLoadFailure(appdeploy.PreparationFailureInternal, errors.New("load_result is missing success"))
		}
		if !*lr.Success {
			if lr.Error == nil || strings.TrimSpace(lr.Error.Kind) == "" {
				return NewLoadFailure(appdeploy.PreparationFailureInternal, errors.New("load_result failure is missing kind"))
			}
			kind, ok := parseLoadFailureKind(lr.Error.Kind)
			if !ok {
				return NewLoadFailure(appdeploy.PreparationFailureInternal, fmt.Errorf("load_result has unknown failure kind %q", lr.Error.Kind))
			}
			if strings.TrimSpace(lr.Error.Message) == "" {
				return NewLoadFailure(appdeploy.PreparationFailureInternal, errors.New("load_result failure is missing message"))
			}
			return NewLoadFailure(kind, fmt.Errorf("%w: %s", errLoadRejected, sanitizeWorkerLogMessage(lr.Error.Message)))
		}
		return nil
	case "task_error":
		return NewLoadFailure(appdeploy.PreparationFailureInternal, errors.New("unexpected task_error during load"))
	default:
		return NewLoadFailure(appdeploy.PreparationFailureInternal, fmt.Errorf("unexpected load response %q", env.Type))
	}
}

func parseLoadFailureKind(value string) (appdeploy.PreparationFailureKind, bool) {
	kind := appdeploy.PreparationFailureKind(value)
	if !kind.Valid() {
		return "", false
	}
	return kind, true
}

func (p *pythonProcess) UnloadRevision(ctx context.Context, revisionID string) error {
	requestID := NewTransportID("unload")
	data, err := json.Marshal(unloadRevisionData{RevisionID: revisionID})
	if err != nil {
		return err
	}
	ch, deregister, err := p.call(ctx, frameEnvelope{Type: "unload_revision", RequestID: requestID, Data: data}, controlBuffer, nil)
	if err != nil {
		return err
	}
	defer deregister()
	select {
	case env, ok := <-ch:
		if !ok {
			return p.lastReaderErr()
		}
		if env.Type != "ack" {
			return fmt.Errorf("unexpected unload response %q", env.Type)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *pythonProcess) RunTask(ctx context.Context, loadedRevision LoadedRevision, task RunTask, events *eventQueue) (result Result, err error) {
	ctx, span := startRuntimeSpan(ctx, p.cfg.RuntimeSignalsEnabled, "apprunner.ipc.run_task",
		trace.WithAttributes(
			attribute.String("apprunner.revision_id", task.RevisionID),
			attribute.String("dify.workflow.id", task.WorkflowID),
		),
	)
	defer func() {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "ipc run task failed")
		}
		span.End()
	}()

	requestID := task.RequestID
	if requestID == "" {
		requestID = NewTransportID("run")
	}
	data, err := json.Marshal(runTaskData{
		TaskID:                   task.TaskID,
		WorkflowRunID:            task.WorkflowRunID,
		WorkflowID:               task.WorkflowID,
		RevisionID:               task.RevisionID,
		ResponseMode:             task.ResponseMode,
		ContentEnabled:           task.IncludeContent,
		TraceID:                  task.TraceID,
		TraceSessionID:           task.TraceSessionID,
		UserID:                   task.UserID,
		UserFrom:                 string(task.UserFrom),
		InvokeFrom:               string(task.InvokeFrom),
		RequestStartedAtUnixNano: task.RequestStartedAt.UnixNano(),
		Payload:                  task.Payload,
		RunSecrets:               task.RunSecrets,
		FileContext:              task.FileContext,
		Chat:                     task.Chat,
		MaxExecutionSteps:        task.MaxExecutionSteps,
	})
	if err != nil {
		return Result{}, fmt.Errorf("%w: marshal run_task: %w", errLocalFrame, err)
	}

	ch, deregister, err := p.call(ctx, frameEnvelope{Type: "run_task", RequestID: requestID, Data: data}, runStreamBuffer, p.telemetryHandler(loadedRevision, task))
	if err != nil {
		return Result{}, err
	}
	defer deregister()

	for {
		select {
		case <-ctx.Done():
			terminal, drainErr := p.drainCancel(ctx, requestID, ch)
			if drainErr != nil {
				return Result{}, drainErr
			}
			// A terminal the worker delivered wins over our cancel, except on deadline: a
			// timed-out run is the runner's own result, not the workflow's.
			if terminal.Type != "task_result" || errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return Result{}, ctx.Err()
			}
			return terminalResult(span, task, terminal)
		case env, ok := <-ch:
			if !ok {
				return Result{}, p.lastReaderErr()
			}
			switch env.Type {
			case "task_event":
				var te taskEventData
				if err := json.Unmarshal(env.Data, &te); err != nil {
					return Result{}, fmt.Errorf("decode task_event: %w", err)
				}
				if te.Kind == "" || !json.Valid(te.PublicPayload) {
					return Result{}, fmt.Errorf("decode task_event: kind and public_payload are required")
				}
				if exhausted := events.Push(Event(te)); exhausted {
					p.recordDrop("event_budget")
					p.logger.Warn("apprunner run exhausted its queued event budget, dropping stream events",
						"worker_id", p.id, "request_id", requestID)
				}
			case "task_result":
				return terminalResult(span, task, env)
			case "task_error":
				var terr taskErrorData
				if err := json.Unmarshal(env.Data, &terr); err != nil {
					return Result{}, fmt.Errorf("decode task_error: %w", err)
				}
				taskError := taskExecutionError(task, "workflow_request_error", "workflow execution failed")
				if terr.Error != nil {
					taskError.Error = *terr.Error
				}
				span.SetAttributes(
					attribute.String("dify.workflow.status", "failed"),
					attribute.String("dify.trace_id", task.TraceID),
					attribute.String("dify.app_id", task.AppID),
				)
				runErr := &remoteTaskError{taskError: taskError}
				span.RecordError(runErr)
				span.SetStatus(codes.Error, "workflow execution failed")
				return Result{}, runErr
			default:
				p.recordDrop("unknown_frame")
				p.logger.Warn("apprunner ipc dropped frame of unknown type",
					"worker_id", p.id, "type", env.Type, "request_id", requestID)
			}
		}
	}
}

func terminalResult(span trace.Span, task RunTask, env frameEnvelope) (Result, error) {
	var tr taskResultData
	if err := json.Unmarshal(env.Data, &tr); err != nil {
		return Result{}, fmt.Errorf("decode task_result: %w", err)
	}
	if !json.Valid(tr.PublicPayload) {
		return Result{}, fmt.Errorf("decode task_result: public_payload is required")
	}
	if tr.EffectiveInputs == nil {
		return Result{}, fmt.Errorf("decode task_result: effective_inputs is required")
	}
	data, err := decodeRunData(tr.Outcome)
	if err != nil {
		return Result{}, fmt.Errorf("decode task_result data: %w", err)
	}
	if task.Chat != nil {
		if err := validateChatOutcome(tr.Chat); err != nil {
			return Result{}, fmt.Errorf("decode task_result chat: %w", err)
		}
	}
	span.SetAttributes(
		attribute.String("dify.workflow.run_id", data.ID),
		attribute.String("dify.workflow.status", data.Status),
		attribute.Float64("dify.workflow.elapsed_time", data.ElapsedTime),
		attribute.Int64("gen_ai.usage.total_tokens", int64(data.TotalTokens)),
		attribute.String("dify.trace_id", task.TraceID),
		attribute.String("dify.app_id", task.AppID),
	)
	if data.Status != "succeeded" {
		span.SetStatus(codes.Error, "workflow "+data.Status)
	}
	return Result{
		WorkflowRunID:   task.WorkflowRunID,
		Data:            data,
		EffectiveInputs: tr.EffectiveInputs,
		Chat:            tr.Chat,
		PublicPayload:   tr.PublicPayload,
	}, nil
}

func validateChatOutcome(chat *ChatOutcome) error {
	if chat == nil {
		return errors.New("chat outcome is required")
	}
	if chat.RequestStartedAtUnixNano <= 0 ||
		chat.RequestFinishedAtUnixNano < chat.RequestStartedAtUnixNano {
		return errors.New("request timing boundaries are invalid")
	}
	if chat.FirstOutputAtUnixNano == nil && chat.LastOutputAtUnixNano == nil {
		return nil
	}
	if chat.FirstOutputAtUnixNano == nil || chat.LastOutputAtUnixNano == nil ||
		*chat.FirstOutputAtUnixNano < chat.RequestStartedAtUnixNano ||
		*chat.LastOutputAtUnixNano < *chat.FirstOutputAtUnixNano ||
		*chat.LastOutputAtUnixNano > chat.RequestFinishedAtUnixNano {
		return errors.New("output timing boundaries are invalid")
	}
	return nil
}

func (p *pythonProcess) cancelTask(ctx context.Context, requestID string) error {
	return p.writeFrame(ctx, frameEnvelope{Type: "cancel_task", RequestID: requestID})
}

// drainCancel waits out the grace window for the terminal frame the worker still owes.
func (p *pythonProcess) drainCancel(ctx context.Context, requestID string, ch <-chan frameEnvelope) (frameEnvelope, error) {
	cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), p.cfg.CancelGrace)
	defer cancel()

	if err := p.cancelTask(cancelCtx, requestID); err != nil {
		p.recordCancel("escalated")
		if cancelCtx.Err() != nil {
			return frameEnvelope{}, fmt.Errorf("%w: %w", errCancelGraceTimeout, ctx.Err())
		}
		return frameEnvelope{}, err
	}
	for {
		select {
		case env, ok := <-ch:
			if !ok {
				p.recordCancel("escalated")
				return frameEnvelope{}, p.lastReaderErr()
			}
			switch env.Type {
			case "task_result", "task_error":
				p.recordCancel("graceful")
				return env, nil
			}
		case <-cancelCtx.Done():
			p.recordCancel("escalated")
			return frameEnvelope{}, fmt.Errorf("%w: %w", errCancelGraceTimeout, ctx.Err())
		}
	}
}

func (p *pythonProcess) recordCancel(outcome string) {
	p.metrics.RecordCancel(context.Background(), outcome)
}

func decodeRunData(raw json.RawMessage) (WorkflowRunData, error) {
	var out WorkflowRunData
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	// A missing status is an unanswered run, not an empty success.
	if strings.TrimSpace(out.Status) == "" {
		return out, fmt.Errorf("status is required")
	}
	return out, nil
}

// transportRunError is the single source for both the client-visible error code
// and the metric reason label, so the two can never drift.
func transportRunError(err error) (code, message string) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "request_timeout", "request timed out"
	case errors.Is(err, context.Canceled), errors.Is(err, errCancelGraceTimeout):
		return "request_canceled", "request canceled"
	case errors.Is(err, errFrameTooLarge):
		return "request_too_large", "request payload is too large"
	default:
		return "workflow_request_error", "workflow request failed"
	}
}

func taskErrorFromRunError(task RunTask, err error) TaskError {
	var remoteErr *remoteTaskError
	if errors.As(err, &remoteErr) {
		return remoteErr.taskError
	}
	code, message := transportRunError(err)
	return taskExecutionError(task, code, message)
}
