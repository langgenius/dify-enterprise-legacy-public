package apprunner

import (
	"context"
	"errors"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/telemetry"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

const (
	WorkflowStatusSucceeded = "succeeded"
	WorkflowStatusFailed    = "failed"
	// noWorkerTerminalMessage is read by whoever opens the run in the console: nothing
	// in the workflow needs fixing, and the steps it had already taken are not rolled back.
	noWorkerTerminalMessage = "the runtime stopped before this run reported a result, " +
		"so how far the workflow got is unknown and any steps it had already taken still took effect"

	workflowStatusStopped          = "stopped"
	workflowStatusPartialSucceeded = "partial-succeeded"
)

type runOutcome struct {
	Outcome    *worker.Outcome
	CanceledBy error
	WorkflowID string
	RunID      string
	Elapsed    time.Duration
	StartedAt  time.Time
	FinishedAt time.Time
}

func (o runOutcome) workflowRun() WorkflowRunData {
	switch {
	case errors.Is(o.CanceledBy, errRevisionRetired):
		return o.unreportedRun(workflowStatusStopped, "deployment changed while the run was active")
	case o.Outcome == nil:
		return o.unreportedRun(appdeploy.WorkflowStatusAbandoned, noWorkerTerminalMessage)
	case o.Outcome.Error != nil:
		return o.unreportedRun(WorkflowStatusFailed, o.Outcome.Error.Error.Message)
	default:
		data := o.Outcome.Result.Data
		data.ID = o.RunID
		data.WorkflowID = o.WorkflowID
		return data
	}
}

func (o runOutcome) unreportedRun(status, message string) WorkflowRunData {
	return WorkflowRunData{
		ID:          o.RunID,
		WorkflowID:  o.WorkflowID,
		Status:      status,
		ElapsedTime: o.Elapsed.Seconds(),
		Error:       &message,
	}
}

func (o runOutcome) effectiveInputs() map[string]any {
	if o.Outcome == nil || o.Outcome.Error != nil {
		return nil
	}
	return o.Outcome.Result.EffectiveInputs
}

func (r *Runner) emitRunTelemetry(
	ctx context.Context,
	record admittedRun,
	outcome runOutcome,
) {
	target := record.target
	req := record.req
	chat := record.chat
	if req.Attribution.invokeFrom == runtimeidentity.InvokeFromDebugger {
		return
	}
	conversationID, messageID := chatIdentity(chat)
	data := outcome.workflowRun()
	status := data.Status
	r.metrics.ObserveAndEmit(ctx, telemetry.WorkflowRunEvent{
		RunID:            data.ID,
		TraceRunID:       data.ID,
		WorkflowID:       data.WorkflowID,
		WorkflowVersion:  record.workflowVersion,
		Status:           status,
		Failed:           status == WorkflowStatusFailed || status == appdeploy.WorkflowStatusAbandoned,
		DurationSeconds:  data.ElapsedTime,
		TotalSteps:       data.TotalSteps,
		TotalTokens:      data.TotalTokens,
		PromptTokens:     data.Usage.PromptTokens,
		CompletionTokens: data.Usage.CompletionTokens,
		CreatedAtUnix:    data.CreatedAt,
		FinishedAtUnix:   data.FinishedAt,
		AppID:            target.AppID,
		AppName:          record.appName,
		TenantID:         target.TenantID,
		WorkspaceName:    record.workspaceName,
		RevisionID:       target.RevisionID,
		EnvironmentID:    target.EnvironmentID,
		DeploymentID:     target.DeploymentID,
		ResponseMode:     req.ResponseMode,
		CreatedBy:        req.UserID,
		CreatedByRole:    req.Attribution.createdByRole,
		InvokedBy:        req.Attribution.invokedBy(),
		DifyTraceID:      req.TraceID,
		InvokeFrom:       req.Attribution.invokeFrom,
		Error:            data.Error,
		ConversationID:   conversationID,
		MessageID:        messageID,
		IncludeContent:   r.includeContent(),
		Inputs:           outcome.effectiveInputs(),
		Outputs:          data.Outputs,
		Query:            chatQuery(chat),
	})
	if chat != nil {
		r.emitMessageTelemetry(ctx, target, req, chat, data, outcome)
	}
}

func chatIdentity(chat *worker.ChatTurn) (conversationID, messageID string) {
	if chat == nil {
		return "", ""
	}
	return chat.ConversationID, chat.MessageID
}

func chatQuery(chat *worker.ChatTurn) string {
	if chat == nil {
		return ""
	}
	return chat.Query
}

func (r *Runner) emitMessageTelemetry(
	ctx context.Context,
	target WorkflowTarget,
	req WorkflowRunRequest,
	chat *worker.ChatTurn,
	data WorkflowRunData,
	outcome runOutcome,
) {
	timings, ok := messageDurations(outcome)
	if !ok {
		return
	}
	status, failure := messageTelemetryStatus(outcome.Outcome)
	r.metrics.ObserveAndEmitMessage(ctx, telemetry.MessageRunEvent{
		MessageID:         chat.MessageID,
		ConversationID:    chat.ConversationID,
		WorkflowRunID:     data.ID,
		WorkflowID:        data.WorkflowID,
		AppID:             target.AppID,
		TenantID:          target.TenantID,
		UserID:            req.UserID,
		DifyTraceID:       req.TraceID,
		Status:            status,
		Error:             failure,
		InvokeFrom:        string(req.Attribution.invokeFrom),
		ConversationMode:  chatAppMode,
		DurationSeconds:   timings.duration,
		PromptTokens:      data.Usage.PromptTokens,
		CompletionTokens:  data.Usage.CompletionTokens,
		TotalTokens:       data.Usage.TotalTokens,
		TimeToFirstToken:  timings.timeToFirstToken,
		StreamingDuration: timings.streamingDuration,
		Streaming:         timings.timeToFirstToken != nil,
		IncludeContent:    r.includeContent(),
		Inputs:            "",
		Outputs:           chatAnswer(data),
	})
}

type messageTimings struct {
	duration          float64
	timeToFirstToken  *float64
	streamingDuration *float64
}

func messageDurations(outcome runOutcome) (messageTimings, bool) {
	if outcome.Outcome == nil || outcome.Outcome.Error != nil {
		if outcome.StartedAt.IsZero() || outcome.FinishedAt.Before(outcome.StartedAt) {
			return messageTimings{}, false
		}
		return messageTimings{duration: outcome.FinishedAt.Sub(outcome.StartedAt).Seconds()}, true
	}
	chat := outcome.Outcome.Result.Chat
	if chat == nil || chat.RequestStartedAtUnixNano <= 0 ||
		chat.RequestFinishedAtUnixNano < chat.RequestStartedAtUnixNano {
		return messageTimings{}, false
	}
	timings := messageTimings{duration: nanosToSeconds(chat.RequestFinishedAtUnixNano - chat.RequestStartedAtUnixNano)}
	if chat.FirstOutputAtUnixNano == nil ||
		*chat.FirstOutputAtUnixNano < chat.RequestStartedAtUnixNano ||
		*chat.FirstOutputAtUnixNano > chat.RequestFinishedAtUnixNano {
		return timings, true
	}
	timeToFirstToken := nanosToSeconds(*chat.FirstOutputAtUnixNano - chat.RequestStartedAtUnixNano)
	timings.timeToFirstToken = &timeToFirstToken
	if chat.LastOutputAtUnixNano == nil ||
		*chat.LastOutputAtUnixNano < *chat.FirstOutputAtUnixNano ||
		*chat.LastOutputAtUnixNano > chat.RequestFinishedAtUnixNano {
		return timings, true
	}
	streamingDuration := nanosToSeconds(*chat.LastOutputAtUnixNano - *chat.FirstOutputAtUnixNano)
	timings.streamingDuration = &streamingDuration
	return timings, true
}

func nanosToSeconds(nanos int64) float64 {
	return float64(nanos) / float64(time.Second)
}

func messageTelemetryStatus(outcome *worker.Outcome) (status, failure string) {
	status, failure = chatTurnStatus(outcome)
	if status == enterpriseclient.ChatTurnStatusError {
		return "error", failure
	}
	return "normal", ""
}
