package apprunner

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

const (
	chatAnswerOutputKey = "answer"
	chatAppMode         = "advanced-chat"

	chatCommitInitialBackoff = 500 * time.Millisecond
	chatCommitMaxBackoff     = 5 * time.Second
	chatCommitBudget         = 30 * time.Second
)

// chatBlockingResponse mirrors Dify's blocking chat body field for field, so a
// client written against chat-messages needs no branch for a deployed app.
type chatBlockingResponse struct {
	Event          string         `json:"event"`
	TaskID         string         `json:"task_id"`
	ID             string         `json:"id"`
	MessageID      string         `json:"message_id"`
	ConversationID string         `json:"conversation_id"`
	Mode           string         `json:"mode"`
	Answer         string         `json:"answer"`
	Metadata       map[string]any `json:"metadata"`
	CreatedAt      int64          `json:"created_at"`
}

// chatBlockingPayload replaces the workflow-shaped blocking body the worker
// produced; streaming keeps the worker's frames untouched.
func chatBlockingPayload(record admittedRun, outcome *worker.Outcome) json.RawMessage {
	if record.chat == nil ||
		record.req.ResponseMode != ResponseModeBlocking ||
		outcome == nil ||
		outcome.Error != nil {
		return nil
	}
	data := outcome.Result.Data
	body, err := json.Marshal(chatBlockingResponse{
		Event:          "message",
		TaskID:         record.req.TaskID,
		ID:             record.chat.MessageID,
		MessageID:      record.chat.MessageID,
		ConversationID: record.chat.ConversationID,
		Mode:           chatAppMode,
		Answer:         chatAnswer(data),
		Metadata:       chatMetadata(record, outcome),
		CreatedAt:      data.CreatedAt,
	})
	if err != nil {
		return nil
	}
	return body
}

func chatAnswer(data WorkflowRunData) string {
	answer, _ := data.Outputs[chatAnswerOutputKey].(string)
	return answer
}

// Dify keeps the usage for the debugger and the service api and strips it for
// every other caller, the webapp included; the worker already strips the streaming
// message_end. The strip works on a copy because the ledger commit reads the same map.
func chatMetadata(record admittedRun, outcome *worker.Outcome) map[string]any {
	if outcome == nil || outcome.Result.Chat == nil || outcome.Result.Chat.Metadata == nil {
		return map[string]any{}
	}
	metadata := outcome.Result.Chat.Metadata
	switch record.req.Attribution.invokeFrom {
	case runtimeidentity.InvokeFromDebugger, runtimeidentity.InvokeFromServiceAPI:
		return metadata
	}
	simple := maps.Clone(metadata)
	delete(simple, "usage")
	return simple
}

// commitChatTurn closes the conversation ledger entry BeginRun opened. The
// control plane treats an already-closed turn as this call having landed, so a
// retry cannot double-write the answer.
func (r *Runner) commitChatTurn(ctx context.Context, record admittedRun, outcome *worker.Outcome) error {
	if record.chat == nil {
		return nil
	}
	return r.commitChatTurnWithRetry(ctx, record.target, record.chat, commitChatTurnRequest(record, outcome))
}

// abandonChatTurn closes a message whose run never reached the worker: BeginRun
// opened it, and nothing else will ever write an answer into it.
func (r *Runner) abandonChatTurn(
	ctx context.Context,
	target WorkflowTarget,
	admission runAdmission,
	failure string,
) {
	if admission.chat == nil {
		return
	}
	request := enterpriseclient.CommitChatTurnRequest{
		Revision:  chatTurnRevision(target),
		MessageID: admission.chat.MessageID,
		Status:    enterpriseclient.ChatTurnStatusError,
		Error:     failure,
		Files:     userChatTurnFiles(admission.fileContext),
	}
	go func() {
		_ = r.commitChatTurnWithRetry(ctx, target, admission.chat, request)
	}()
}

// A transport failure is worth waiting out: an uncommitted turn costs the client
// its answer, while a rejection the control plane decided will not change.
func (r *Runner) commitChatTurnWithRetry(
	ctx context.Context,
	target WorkflowTarget,
	chat *worker.ChatTurn,
	request enterpriseclient.CommitChatTurnRequest,
) error {
	budget := chatCommitBudget
	backoff := chatCommitInitialBackoff
	for attempt := 1; ; attempt++ {
		err := r.controlPlane.CommitChatTurn(ctx, request)
		if err == nil {
			return nil
		}
		retryable := enterpriseclient.IsTransient(err) || enterpriseclient.IsUnauthenticated(err)
		if retryable && backoff <= budget {
			r.chatCommitSleep(backoff)
			budget -= backoff
			backoff = min(backoff*2, chatCommitMaxBackoff)
			continue
		}
		r.logger.Error("apprunner chat turn commit failed",
			"deployment_id", target.DeploymentID,
			"revision_id", target.RevisionID,
			"conversation_id", chat.ConversationID,
			"message_id", chat.MessageID,
			"attempts", attempt,
			"error", err,
		)
		return err
	}
}

func commitChatTurnRequest(record admittedRun, outcome *worker.Outcome) enterpriseclient.CommitChatTurnRequest {
	status, failure := chatTurnStatus(outcome)
	if errors.Is(record.canceledBy, errRevisionRetired) {
		status = enterpriseclient.ChatTurnStatusStopped
		failure = ""
	}
	request := enterpriseclient.CommitChatTurnRequest{
		Revision:  chatTurnRevision(record.target),
		MessageID: record.chat.MessageID,
		Status:    status,
		Error:     failure,
		Files:     chatTurnFiles(record, outcome),
	}
	if outcome == nil || outcome.Error != nil {
		return request
	}
	data := outcome.Result.Data
	request.Answer = chatAnswer(data)
	request.TotalTokens = int64(data.TotalTokens)
	if chat := outcome.Result.Chat; chat != nil {
		usage, _ := chat.Metadata["usage"].(map[string]any)
		request.Usage = usage
		for _, update := range chat.VariableUpdates {
			request.VariableUpdates = append(request.VariableUpdates, enterpriseclient.ChatVariable{
				Name:      update.Name,
				ValueType: update.ValueType,
				Data:      update.Data,
			})
		}
	}
	return request
}

func chatTurnRevision(target WorkflowTarget) enterpriseclient.AssignedRevisionRef {
	return enterpriseclient.AssignedRevisionRef{
		TenantID:      target.TenantID,
		AppID:         target.AppID,
		EnvironmentID: target.EnvironmentID,
		DeploymentID:  target.DeploymentID,
		RevisionID:    target.RevisionID,
		Generation:    target.Generation,
	}
}

// chatTurnStatus keeps a stopped turn out of the error bucket: a run the user
// cancelled, and one the runner never heard a verdict for, both leave a partial
// answer rather than a failure.
func chatTurnStatus(outcome *worker.Outcome) (status, failure string) {
	switch {
	case outcome == nil:
		return enterpriseclient.ChatTurnStatusStopped, ""
	case outcome.Error != nil:
		if outcome.Error.Error.Code == string(RunFailureRequestCanceled) {
			return enterpriseclient.ChatTurnStatusStopped, ""
		}
		return enterpriseclient.ChatTurnStatusError, outcome.Error.Error.Message
	}
	data := outcome.Result.Data
	switch data.Status {
	case WorkflowStatusSucceeded, workflowStatusPartialSucceeded:
		return enterpriseclient.ChatTurnStatusNormal, ""
	case workflowStatusStopped:
		return enterpriseclient.ChatTurnStatusStopped, ""
	default:
		failure = ""
		if data.Error != nil {
			failure = *data.Error
		}
		return enterpriseclient.ChatTurnStatusError, failure
	}
}

func chatTurnFiles(record admittedRun, outcome *worker.Outcome) []enterpriseclient.ChatMessageFile {
	return append(userChatTurnFiles(record.fileContext), assistantChatTurnFiles(outcome)...)
}

func userChatTurnFiles(files *worker.RunFiles) []enterpriseclient.ChatMessageFile {
	out := make([]enterpriseclient.ChatMessageFile, 0)
	if files == nil {
		return out
	}
	for _, file := range files.Files {
		out = append(out, enterpriseclient.ChatMessageFile{
			ID:        file.ID,
			Kind:      file.Kind,
			Name:      file.Name,
			Extension: file.Extension,
			MIMEType:  file.MIMEType,
			Size:      file.Size,
			BelongsTo: enterpriseclient.ChatMessageFileBelongsToUser,
		})
	}
	return out
}

func assistantChatTurnFiles(outcome *worker.Outcome) []enterpriseclient.ChatMessageFile {
	if outcome == nil || outcome.Result.Chat == nil {
		return nil
	}
	out := make([]enterpriseclient.ChatMessageFile, 0, len(outcome.Result.Chat.Files))
	for _, file := range outcome.Result.Chat.Files {
		out = append(out, enterpriseclient.ChatMessageFile{
			ID:        file.ID,
			Kind:      file.Kind,
			Name:      file.Name,
			Extension: file.Extension,
			MIMEType:  file.MIMEType,
			Size:      file.Size,
			BelongsTo: enterpriseclient.ChatMessageFileBelongsToAssistant,
		})
	}
	return out
}

func beginRunChat(req WorkflowRunRequest) *enterpriseclient.BeginRunChat {
	if req.Chat == nil {
		return nil
	}
	return &enterpriseclient.BeginRunChat{
		ConversationID:  req.Chat.ConversationID,
		ParentMessageID: req.Chat.ParentMessageID,
		Query:           req.Chat.Query,
		Inputs:          req.Inputs,
		TaskID:          req.TaskID,
	}
}

func workerChatTurn(chat *enterpriseclient.ChatTurnContext, req WorkflowRunRequest) *worker.ChatTurn {
	if chat == nil || req.Chat == nil {
		return nil
	}
	turn := &worker.ChatTurn{
		ConversationID: chat.ConversationID,
		MessageID:      chat.MessageID,
		Query:          req.Chat.Query,
		DialogueCount:  chat.DialogueCount,
	}
	for _, history := range chat.History {
		turn.History = append(turn.History, worker.ChatHistory{
			Query:  history.Query,
			Answer: history.Answer,
			Files:  workerChatHistoryFiles(history.Files),
		})
	}
	for _, variable := range chat.Variables {
		turn.Variables = append(turn.Variables, worker.ChatVariable{
			Name:      variable.Name,
			ValueType: variable.ValueType,
			Data:      variable.Data,
		})
	}
	return turn
}

func workerChatHistoryFiles(files []enterpriseclient.ChatMessageFile) []worker.ChatHistoryFile {
	out := make([]worker.ChatHistoryFile, 0, len(files))
	for _, file := range files {
		out = append(out, worker.ChatHistoryFile{
			RunFile: worker.RunFile{
				ID:        file.ID,
				Kind:      file.Kind,
				Name:      file.Name,
				Extension: file.Extension,
				MIMEType:  file.MIMEType,
				Size:      file.Size,
			},
			BelongsTo: file.BelongsTo,
		})
	}
	return out
}
