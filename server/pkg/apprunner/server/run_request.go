package server

import (
	"encoding/json"

	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
)

// runRequestFields is the part of a run request that survives binding: what the
// two routes bind differs, what the runner is handed does not.
type runRequestFields struct {
	ParentMessageID json.RawMessage
	Inputs          map[string]any
	ResponseMode    *string
	User            string
	Files           []any
	TraceID         string
	TraceSessionID  json.RawMessage
	Chat            *apprunner.ChatRequest
}

type workflowRunBody struct {
	Inputs         map[string]any  `json:"inputs"`
	ResponseMode   *string         `json:"response_mode"`
	User           string          `json:"user"`
	Files          []any           `json:"files,omitempty"`
	TraceID        string          `json:"trace_id,omitempty"`
	TraceSessionID json.RawMessage `json:"trace_session_id,omitempty"`
}

func (b workflowRunBody) fields() runRequestFields {
	return runRequestFields{
		Inputs:         b.Inputs,
		ResponseMode:   b.ResponseMode,
		User:           b.User,
		Files:          b.Files,
		TraceID:        b.TraceID,
		TraceSessionID: b.TraceSessionID,
	}
}

type chatMessageBody struct {
	ParentMessageID json.RawMessage `json:"parent_message_id"`
	Query           string          `json:"query"`
	ConversationID  string          `json:"conversation_id,omitempty"`
	Inputs          map[string]any  `json:"inputs"`
	ResponseMode    *string         `json:"response_mode"`
	User            string          `json:"user"`
	Files           []any           `json:"files,omitempty"`
	TraceID         string          `json:"trace_id,omitempty"`
	TraceSessionID  json.RawMessage `json:"trace_session_id,omitempty"`
}

func (b chatMessageBody) fields() runRequestFields {
	return runRequestFields{
		ParentMessageID: b.ParentMessageID,
		Inputs:          b.Inputs,
		ResponseMode:    b.ResponseMode,
		User:            b.User,
		Files:           b.Files,
		TraceID:         b.TraceID,
		TraceSessionID:  b.TraceSessionID,
		Chat: &apprunner.ChatRequest{
			Query:          b.Query,
			ConversationID: b.ConversationID,
		},
	}
}
