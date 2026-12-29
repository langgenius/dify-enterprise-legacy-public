package apprunner

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
)

const messageEndEventKind = "message_end"

// ErrRunNoTerminal reports a run whose worker never sent an outcome: the client
// is told the runner failed, not the workflow.
var ErrRunNoTerminal = errors.New("workflow execution ended without terminal result")

type Event = worker.Event

type runStream struct {
	nextEvent     func(context.Context) (Event, bool)
	discardEvents func()
	outcome       <-chan worker.Outcome
}

func adaptRunStream(stream *worker.RunStream) runStream {
	return runStream{
		nextEvent:     stream.NextEvent,
		discardEvents: stream.DiscardEvents,
		outcome:       stream.Outcome,
	}
}

type RunTerminal struct {
	WorkflowRunID string
	Payload       json.RawMessage
	// Preceding is the frame Payload must follow, held back until the run is
	// settled: a chat turn's message_end announces an answer that is saved.
	Preceding json.RawMessage
	Chat      *RunTerminalChat
	Failure   *RunFailure
}

type RunTerminalChat struct {
	ConversationID string
	MessageID      string
	CreatedAt      int64
}

type RunSession struct {
	workflowRunID string
	events        chan Event
	cancel        context.CancelCauseFunc
	done          chan struct{}
	// messageEnd is written and read by the finalizer alone.
	messageEnd json.RawMessage
	// done is the barrier that publishes terminal and terminalErr.
	terminal    RunTerminal
	terminalErr error
}

func newRunSession(workflowRunID string, cancel context.CancelCauseFunc) *RunSession {
	return &RunSession{
		workflowRunID: workflowRunID,
		events:        make(chan Event),
		cancel:        cancel,
		done:          make(chan struct{}),
	}
}

func (s *RunSession) WorkflowRunID() string {
	return s.workflowRunID
}

// Events closes before Wait's terminal becomes visible; a blocking run delivers none.
func (s *RunSession) Events() <-chan Event {
	return s.events
}

func (s *RunSession) Wait(ctx context.Context) (RunTerminal, error) {
	select {
	case <-s.done:
		return s.terminal, s.terminalErr
	case <-ctx.Done():
		return RunTerminal{}, ctx.Err()
	}
}

func (s *RunSession) Cancel(cause error) {
	s.cancel(cause)
}

func (s *RunSession) pump(ctx context.Context, stream runStream, deliver bool) *worker.Outcome {
	s.forwardEvents(ctx, stream.nextEvent, stream.discardEvents, deliver)
	var outcome *worker.Outcome
	for reported := range stream.outcome {
		outcome = &reported
	}
	return outcome
}

func (s *RunSession) forwardEvents(
	ctx context.Context,
	next func(context.Context) (Event, bool),
	discard func(),
	deliver bool,
) {
	defer close(s.events)
	if !deliver {
		discard()
		return
	}
	for {
		event, ok := next(ctx)
		if !ok {
			if ctx.Err() != nil {
				discard()
			}
			return
		}
		// message_end claims the answer is saved, so it waits for the commit.
		if event.Kind == messageEndEventKind {
			s.messageEnd = event.PublicPayload
			continue
		}
		select {
		case s.events <- event:
		case <-ctx.Done():
			discard()
			return
		}
	}
}

func (s *RunSession) finish(terminal RunTerminal, err error) {
	s.terminal = terminal
	s.terminalErr = err
	close(s.done)
}

func newRunTerminal(
	outcome *worker.Outcome,
	record admittedRun,
	commitErr error,
	preceding json.RawMessage,
) (RunTerminal, error) {
	if outcome == nil {
		return RunTerminal{}, ErrRunNoTerminal
	}
	terminal := RunTerminal{}
	if record.chat != nil {
		terminal.Chat = &RunTerminalChat{
			ConversationID: record.chat.ConversationID,
			MessageID:      record.chat.MessageID,
			CreatedAt:      record.startedAt.Unix(),
		}
	}
	if outcome.Error != nil {
		terminal.WorkflowRunID = outcome.Error.WorkflowRunID
		terminal.Failure = &RunFailure{
			Code:    runFailureCode(outcome.Error.Error.Code),
			Message: outcome.Error.Error.Message,
		}
	} else {
		terminal.WorkflowRunID = outcome.Result.WorkflowRunID
		if record.chat != nil && record.req.ResponseMode == ResponseModeBlocking && outcome.Result.Data.Status == WorkflowStatusFailed {
			_, failure := chatTurnStatus(outcome)
			terminal.Failure = &RunFailure{
				Code:    RunFailureInvalidParam,
				Message: "Run failed: " + failure,
			}
		} else {
			terminal.Payload = outcome.Result.PublicPayload
			if chatPayload := chatBlockingPayload(record, outcome); chatPayload != nil {
				terminal.Payload = chatPayload
			}
			terminal.Preceding = preceding
		}
	}
	// An answer no conversation kept is a failed turn however well it ran.
	if commitErr != nil && record.chat != nil {
		terminal.Payload = nil
		terminal.Preceding = nil
		terminal.Failure = &RunFailure{
			Code:    RunFailureChatTurnNotPersisted,
			Message: DifyInternalErrorMessage,
		}
	}
	return terminal, nil
}
