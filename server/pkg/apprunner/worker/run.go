package worker

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
)

type Payload struct {
	Inputs map[string]any `json:"inputs"`
	Files  []any          `json:"files"`
}

type FileLimits struct {
	FileSizeLimit           int64 `json:"file_size_limit"`
	ImageFileSizeLimit      int64 `json:"image_file_size_limit"`
	AudioFileSizeLimit      int64 `json:"audio_file_size_limit"`
	VideoFileSizeLimit      int64 `json:"video_file_size_limit"`
	WorkflowFileUploadLimit int64 `json:"workflow_file_upload_limit"`
	BatchCountLimit         int64 `json:"batch_count_limit"`
}

type ProduceLimits struct {
	MaxOutputFiles int64 `json:"max_output_files"`
}

// RunFile is a descriptor of a file a run carries, never a URL: a URL is a
// transient view the control plane signs on use.
type RunFile struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Extension string `json:"extension,omitempty"`
	MIMEType  string `json:"mime_type"`
	Size      int64  `json:"size"`
}

type RunFiles struct {
	Grant         string        `json:"grant,omitempty"`
	ExpiresAt     int64         `json:"expires_at,omitempty"`
	Limits        FileLimits    `json:"limits"`
	ProduceLimits ProduceLimits `json:"produce_limits"`
	Files         []RunFile     `json:"files,omitempty"`
}

// ChatTurn is the conversation state one chat run executes against, assembled
// by the control plane at admission: the worker never reads the ledger.
type ChatTurn struct {
	ConversationID string         `json:"conversation_id"`
	MessageID      string         `json:"message_id"`
	Query          string         `json:"query"`
	DialogueCount  int64          `json:"dialogue_count"`
	History        []ChatHistory  `json:"history,omitempty"`
	Variables      []ChatVariable `json:"conversation_variables,omitempty"`
}

type ChatHistory struct {
	Query  string            `json:"query"`
	Answer string            `json:"answer"`
	Files  []ChatHistoryFile `json:"files,omitempty"`
}

type ChatHistoryFile struct {
	RunFile
	BelongsTo string `json:"belongs_to"` // question or answer: decides where the replay attaches the file
}

type ChatVariable struct {
	Name      string `json:"name"`
	ValueType string `json:"value_type"`
	Data      string `json:"data"`
}

type ChatOutcome struct {
	Metadata                  map[string]any `json:"metadata,omitempty"`
	Files                     []RunFile      `json:"files,omitempty"`
	VariableUpdates           []ChatVariable `json:"variable_updates,omitempty"`
	RequestStartedAtUnixNano  int64          `json:"request_started_at_unix_nano"`
	RequestFinishedAtUnixNano int64          `json:"request_finished_at_unix_nano"`
	FirstOutputAtUnixNano     *int64         `json:"first_output_at_unix_nano,omitempty"`
	LastOutputAtUnixNano      *int64         `json:"last_output_at_unix_nano,omitempty"`
}

type RunTask struct {
	RequestID        string
	TaskID           string
	WorkflowRunID    string
	WorkflowID       string
	RevisionID       string
	AppID            string
	ResponseMode     string
	TraceID          string
	TraceSessionID   string
	UserID           string
	UserFrom         runtimeidentity.UserFrom
	InvokeFrom       runtimeidentity.InvokeFrom
	RequestStartedAt time.Time
	Payload          Payload
	FileContext      *RunFiles
	IncludeContent   bool
	RunSecrets       *RunSecrets
	MaxExecutionTime time.Duration
	// MaxExecutionSteps is enforced by the python engine; MaxExecutionTime is
	// enforced here, so the engine is never handed a time limit.
	MaxExecutionSteps int64
	Chat              *ChatTurn
}

type RunCredential struct {
	ProviderID string                   `json:"provider_id"`
	Category   appdeploy.PluginCategory `json:"category"`
	Payload    json.RawMessage          `json:"payload"`
}

type TemplateSecretEnv struct {
	TemplateID string `json:"template_id"`
	Key        string `json:"key"`
	Value      string `json:"value"`
}

type RunSecrets struct {
	SecretEnv         map[string]string   `json:"secret_env"`
	TemplateSecretEnv []TemplateSecretEnv `json:"template_secret_env"`
	Credentials       []RunCredential     `json:"credentials"`
	ExpiresAt         time.Time           `json:"-"`
}

type Event struct {
	Kind          string          `json:"kind"`
	PublicPayload json.RawMessage `json:"public_payload"`
}

type TaskFailure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Result struct {
	WorkflowRunID   string          `json:"workflow_run_id"`
	Data            WorkflowRunData `json:"data"`
	EffectiveInputs map[string]any  `json:"effective_inputs"`
	Chat            *ChatOutcome    `json:"chat,omitempty"`
	PublicPayload   json.RawMessage `json:"public_payload"`
}

type TaskError struct {
	WorkflowRunID string
	Error         TaskFailure
}

type Outcome struct {
	Result Result
	Error  *TaskError
}

type RunStream struct {
	events  *eventQueue
	Outcome <-chan Outcome
}

// NextEvent returns the next queued event, or false after cancellation or closure.
func (s *RunStream) NextEvent(ctx context.Context) (Event, bool) {
	return s.events.Next(ctx)
}

// DiscardEvents stops event delivery and releases queued events.
func (s *RunStream) DiscardEvents() {
	s.events.Discard()
}

type job struct {
	ctx         context.Context
	cancel      context.CancelFunc
	task        RunTask
	events      *eventQueue
	outcome     chan Outcome
	outcomeOnce sync.Once
	enqueuedAt  time.Time
}

func (j *job) finish(outcome Outcome) {
	j.outcomeOnce.Do(func() {
		j.outcome <- outcome
	})
}

func (p *Pool) Submit(ctx context.Context, task RunTask) (*RunStream, error) {
	if err := p.lifecycle.admit(); err != nil {
		reason := "not_started"
		if errors.Is(err, errPoolStopped) {
			reason = "stopped"
		}
		p.metrics.RecordSubmit(ctx, "rejected", reason, task.ResponseMode)
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		p.metrics.RecordSubmit(ctx, "rejected", "context_done", task.ResponseMode)
		return nil, err
	}
	if strings.TrimSpace(task.WorkflowID) == "" {
		p.metrics.RecordSubmit(ctx, "rejected", "missing_workflow_id", task.ResponseMode)
		return nil, errors.New("workflow_id is required")
	}
	if task.MaxExecutionTime <= 0 {
		p.metrics.RecordSubmit(ctx, "rejected", "invalid_max_execution_time", task.ResponseMode)
		return nil, errors.New("max_execution_time must be greater than zero")
	}

	_, submitSpan := startRuntimeSpan(ctx, p.cfg.RuntimeSignalsEnabled, "apprunner.worker.submit",
		trace.WithAttributes(
			attribute.String("apprunner.revision_id", task.RevisionID),
			attribute.String("dify.workflow.id", task.WorkflowID),
		),
	)
	defer submitSpan.End()

	runCtx, cancel := context.WithTimeout(ctx, task.MaxExecutionTime)
	events := newEventQueue()
	outcome := make(chan Outcome, 1)
	stream := &RunStream{events: events, Outcome: outcome}
	job := &job{
		ctx:        runCtx,
		cancel:     cancel,
		task:       task,
		events:     events,
		outcome:    outcome,
		enqueuedAt: time.Now(),
	}

	poolCtx := p.lifecycle.context()
	if poolCtx.Err() != nil {
		cancel()
		p.metrics.RecordSubmit(ctx, "rejected", "stopped", task.ResponseMode)
		return nil, errPoolStopped
	}
	select {
	case <-poolCtx.Done():
		cancel()
		p.metrics.RecordSubmit(ctx, "rejected", "stopped", task.ResponseMode)
		return nil, errPoolStopped
	case <-ctx.Done():
		cancel()
		p.metrics.RecordSubmit(ctx, "rejected", "context_done", task.ResponseMode)
		return nil, ctx.Err()
	case p.queue <- job:
		// An enqueued job may already be executing, so shutdown is expressed
		// through the stream's terminal outcome rather than a submit error.
		if p.lifecycle.shuttingDown() {
			p.failQueuedJobs()
		}
		p.metrics.RecordSubmit(ctx, "accepted", "", task.ResponseMode)
		return stream, nil
	default:
		cancel()
		p.metrics.RecordSubmit(ctx, "rejected", "queue_full", task.ResponseMode)
		return nil, ErrQueueFull
	}
}

// A nil loadedRevision means the process does not hold the revision the job asked
// for; replaceReason is empty when the run ended on its own.
func (p *Pool) execute(workerID int, process *workerProcess, loadedRevision *LoadedRevision, job *job) (replaceReason string) {
	defer func() {
		job.events.Close()
		close(job.outcome)
		job.cancel()
	}()
	p.active.Add(1)
	defer p.active.Add(-1)

	if err := job.ctx.Err(); err != nil {
		code := "request_canceled"
		message := "request canceled"
		if errors.Is(err, context.DeadlineExceeded) {
			code = "request_timeout"
			message = "request timed out"
			p.metrics.RecordTaskTimeout(job.ctx, job.task.ResponseMode)
		}
		taskErr := taskExecutionError(job.task, code, message)
		job.finish(Outcome{Error: &taskErr})
		return ""
	}

	queueWait := time.Since(job.enqueuedAt)
	executeStart := time.Now()
	result := "success"
	reason := ""
	defer func() {
		p.metrics.RecordQueueWait(job.ctx, queueWait, job.task.ResponseMode)
		p.metrics.RecordTaskDuration(job.ctx, time.Since(executeStart), result, reason, job.task.ResponseMode)
	}()

	_, queueWaitSpan := startRuntimeSpan(job.ctx, p.cfg.RuntimeSignalsEnabled, "apprunner.worker.queue_wait",
		trace.WithTimestamp(job.enqueuedAt),
		trace.WithAttributes(attribute.String("apprunner.revision_id", job.task.RevisionID)),
	)
	queueWaitSpan.End()

	ctx, execSpan := startRuntimeSpan(job.ctx, p.cfg.RuntimeSignalsEnabled, "apprunner.worker.execute",
		trace.WithAttributes(
			attribute.Int("apprunner.worker_id", workerID),
			attribute.String("apprunner.revision_id", job.task.RevisionID),
			attribute.String("dify.workflow.id", job.task.WorkflowID),
		),
	)
	defer execSpan.End()

	if loadedRevision == nil {
		result = "error"
		reason = "revision_not_loaded"
		execSpan.SetStatus(codes.Error, "revision not loaded")
		taskErr := taskExecutionError(job.task, "revision_not_loaded", "revision is not loaded")
		job.finish(Outcome{Error: &taskErr})
		return ""
	}

	p.cfg.Logger.Info("apprunner worker executing task",
		"worker_id", workerID,
		"revision_id", job.task.RevisionID,
		"task_id", job.task.TaskID,
	)

	taskResult, err := process.ipc.RunTask(ctx, *loadedRevision, job.task, job.events)
	if err != nil {
		result = "error"
		reason = taskErrorCode(err)
		if reason == "request_timeout" {
			p.metrics.RecordTaskTimeout(job.ctx, job.task.ResponseMode)
		}
		execSpan.RecordError(err)
		execSpan.SetStatus(codes.Error, "run task failed")
		p.cfg.Logger.Error("apprunner worker run task failed",
			"worker_id", workerID,
			"revision_id", job.task.RevisionID,
			"task_id", job.task.TaskID,
			"error", err,
		)
		taskErr := taskErrorFromRunError(job.task, err)
		job.finish(Outcome{Error: &taskErr})
		return restartReasonForRunError(err)
	}
	job.finish(Outcome{Result: taskResult})
	return ""
}

func restartReasonForRunError(err error) string {
	var remoteErr *remoteTaskError
	switch {
	case errors.As(err, &remoteErr):
		return ""
	case errors.Is(err, errCancelGraceTimeout):
		return "cancel_timeout"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded), errors.Is(err, errLocalFrame):
		return ""
	default:
		return "transport"
	}
}

func taskExecutionError(task RunTask, code, message string) TaskError {
	return TaskError{
		WorkflowRunID: task.WorkflowRunID,
		Error: TaskFailure{
			Code:    code,
			Message: message,
		},
	}
}

// remoteTaskError does not wrap, so it can never also match a sentinel.
func taskErrorCode(err error) string {
	var remoteErr *remoteTaskError
	if errors.As(err, &remoteErr) && remoteErr.taskError.Error.Code != "" {
		return remoteErr.taskError.Error.Code
	}
	code, _ := transportRunError(err)
	return code
}
