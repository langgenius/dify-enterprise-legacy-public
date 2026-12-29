package telemetry

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/otel/difyid"
)

const eventNameMessageRun = "dify.message.run"

const (
	attrConversationMode         = "dify.conversation.mode"
	attrMessageStatus            = "dify.message.status"
	attrMessageError             = "dify.message.error"
	attrMessageDuration          = "dify.message.duration"
	attrMessageTTFT              = "dify.message.time_to_first_token"
	attrMessageStreamingDuration = "dify.message.streaming_duration"
	attrMessageInputs            = "dify.message.inputs"
	attrMessageOutputs           = "dify.message.outputs"
	attrMessageFromSource        = "dify.message.from_source"
	attrMessageFromEndUserID     = "dify.message.from_end_user_id"
	attrMessageFromAccountID     = "dify.message.from_account_id"
	attrStreaming                = "dify.streaming"
	signalMetricOnly             = "metric_only"
)

type MessageRunEvent struct {
	MessageID, ConversationID, WorkflowRunID, WorkflowID string
	AppID, TenantID, UserID, DifyTraceID                 string
	Status, Error, InvokeFrom, ConversationMode          string
	DurationSeconds                                      float64
	PromptTokens, CompletionTokens, TotalTokens          int
	TimeToFirstToken, StreamingDuration                  *float64
	Streaming                                            bool
	IncludeContent                                       bool
	Inputs, Outputs                                      string
}

func (s OTelSink) EmitMessageRunEvent(ctx context.Context, ev MessageRunEvent) error {
	if ev.MessageID == "" || ev.ConversationID == "" || ev.WorkflowRunID == "" {
		return fmt.Errorf("%w: message telemetry identity is incomplete", errDropped)
	}
	if !s.LogsStdoutEnabled {
		return nil
	}
	traceID, _, err := difyid.SpanContext(ev.WorkflowRunID)
	if err != nil {
		return fmt.Errorf("%w: message trace context: %w", errDropped, err)
	}
	attrs := []slog.Attr{
		slog.String(attrEventName, eventNameMessageRun),
		slog.String(attrEventSignal, signalMetricOnly),
		slog.String(attrLogTraceID, traceID.String()),
		slog.String(attrLogTenantID, ev.TenantID),
		slog.String(attrLogUserID, ev.UserID),
		slog.String(attrDifyTraceID, resolvedDifyTraceID(ev.DifyTraceID, ev.WorkflowRunID)),
		slog.String(attrTenantID, ev.TenantID),
		slog.String(attrAppID, ev.AppID),
		slog.String(attrWorkflowID, ev.WorkflowID),
		slog.String(attrWorkflowRunID, ev.WorkflowRunID),
		slog.String(attrMessageID, ev.MessageID),
		slog.String(attrConversationID, ev.ConversationID),
		slog.String(attrInvokeFrom, ev.InvokeFrom),
		slog.String(attrConversationMode, ev.ConversationMode),
		slog.String(attrGenAIUserID, ev.UserID),
		slog.Int(attrGenAIInputTokens, ev.PromptTokens),
		slog.Int(attrGenAIOutputTokens, ev.CompletionTokens),
		slog.Int(attrGenAITotalTokens, ev.TotalTokens),
		slog.String(attrMessageStatus, ev.Status),
		slog.String(attrMessageError, ev.Error),
		slog.String(attrMessageFromSource, "api"),
		slog.String(attrMessageFromEndUserID, ev.UserID),
		slog.String(attrMessageFromAccountID, ""),
		slog.Float64(attrMessageDuration, ev.DurationSeconds),
		slog.Bool(attrStreaming, ev.Streaming),
	}
	if ev.TimeToFirstToken != nil {
		attrs = append(attrs, slog.Float64(attrMessageTTFT, *ev.TimeToFirstToken))
	}
	if ev.StreamingDuration != nil {
		attrs = append(attrs, slog.Float64(attrMessageStreamingDuration, *ev.StreamingDuration))
	}
	ref := fmt.Sprintf("ref:message_id=%s", ev.MessageID)
	if ev.IncludeContent {
		attrs = append(attrs,
			slog.String(attrMessageInputs, ev.Inputs),
			slog.String(attrMessageOutputs, ev.Outputs),
		)
	} else {
		attrs = append(attrs,
			slog.String(attrMessageInputs, ref),
			slog.String(attrMessageOutputs, ref),
		)
	}
	slog.LogAttrs(ctx, messageLogLevel(ev.Error), "telemetry.metric_only", attrs...)
	return nil
}

func messageLogLevel(messageError string) slog.Level {
	if messageError != "" {
		return slog.LevelError
	}
	return slog.LevelInfo
}
