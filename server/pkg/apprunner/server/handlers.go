package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
)

func runDebugWorkflowHandler(runner *apprunner.DebugRunner) kratoshttp.HandlerFunc {
	return func(ctx kratoshttp.Context) error {
		revisionID := strings.TrimSpace(ctx.Vars().Get("revision_id"))
		target, ok := runner.DebugRunTarget(revisionID)
		if !ok {
			return writeWorkflowError(ctx, http.StatusNotFound,
				"debug_revision_not_found", "debug revision is not loaded")
		}
		var body workflowRunBody
		if err := bindRunBody(ctx, &body); err != nil {
			return writeBindError(ctx, err)
		}
		responseMode := apprunner.ResponseModeBlocking
		if body.ResponseMode != nil {
			responseMode = *body.ResponseMode
		}
		traceSessionID, err := resolveTraceSessionID(ctx.Request(), body.TraceSessionID)
		if err != nil {
			return writeInvalidParam(ctx, err.Error())
		}
		req := apprunner.WorkflowRunRequest{
			Inputs:         body.Inputs,
			ResponseMode:   responseMode,
			UserID:         body.User,
			Files:          body.Files,
			TraceID:        resolveTraceID(ctx.Request(), body.TraceID),
			TraceSessionID: traceSessionID,
		}
		start := time.Now()
		session, err := runner.RunDebugWorkflow(ctx.Request().Context(), target, req)
		if err != nil {
			return writeRunError(ctx, err)
		}
		return serveRun(ctx, newRunDelivery(ctx.Request().Context(), runner.Metrics(), target, responseMode, session, start))
	}
}

func healthzHandler(runner *apprunner.Runner) kratoshttp.HandlerFunc {
	return func(ctx kratoshttp.Context) error {
		return ctx.JSON(http.StatusOK, runner.Health())
	}
}

func readyzHandler(runner *apprunner.Runner) kratoshttp.HandlerFunc {
	return func(ctx kratoshttp.Context) error {
		resp := runner.Ready()
		return ctx.JSON(readinessStatusCode(resp.Status), resp)
	}
}

func readinessStatusCode(status string) int {
	switch status {
	case apprunner.RunnerStatusOK, apprunner.RunnerStatusDegraded:
		return http.StatusOK
	case apprunner.RunnerStatusNotReady:
		return http.StatusServiceUnavailable
	default:
		panic("unknown app runner readiness status")
	}
}

func listRevisionsHandler(runner *apprunner.DebugRunner) kratoshttp.HandlerFunc {
	return func(ctx kratoshttp.Context) error {
		return ctx.JSON(http.StatusOK, runner.DebugRevisions())
	}
}

func loadRevisionHandler(runner *apprunner.DebugRunner) kratoshttp.HandlerFunc {
	return func(ctx kratoshttp.Context) error {
		var req apprunner.DebugLoadRequest
		if err := ctx.Bind(&req); err != nil && !errors.Is(err, io.EOF) {
			return writeBindError(ctx, err)
		}
		resp, err := runner.DebugLoad(ctx, req)
		if err != nil {
			return writeRunError(ctx, err)
		}
		return ctx.JSON(http.StatusOK, resp)
	}
}

func unloadRevisionHandler(runner *apprunner.DebugRunner) kratoshttp.HandlerFunc {
	return func(ctx kratoshttp.Context) error {
		var req apprunner.DebugUnloadRequest
		if err := ctx.Bind(&req); err != nil && !errors.Is(err, io.EOF) {
			return writeBindError(ctx, err)
		}
		resp, err := runner.DebugUnload(ctx, req)
		if err != nil {
			return writeRunError(ctx, err)
		}
		return ctx.JSON(http.StatusOK, resp)
	}
}

func runWorkflowHandler(runner *apprunner.Runner, defaultResponseMode string) kratoshttp.HandlerFunc {
	return func(ctx kratoshttp.Context) error {
		start := time.Now()
		var body workflowRunBody
		if err := bindRunBody(ctx, &body); err != nil {
			return writeBindError(ctx, err)
		}
		return serveRunRequest(ctx, runner, start, defaultResponseMode, body.fields())
	}
}

func runChatMessageHandler(runner *apprunner.Runner, defaultResponseMode string) kratoshttp.HandlerFunc {
	return func(ctx kratoshttp.Context) error {
		start := time.Now()
		var body chatMessageBody
		if err := bindRunBody(ctx, &body); err != nil {
			return writeBindError(ctx, err)
		}
		// A chat turn is the query; there is nothing to answer without it.
		if strings.TrimSpace(body.Query) == "" {
			return writeInvalidParam(ctx, "query is required")
		}
		// A conversation id the control plane cannot parse is a malformed
		// request, not an unavailable conversation service.
		if body.ConversationID != "" && uuid.Validate(body.ConversationID) != nil {
			return writeInvalidParam(ctx, "conversation_id is invalid")
		}
		return serveRunRequest(ctx, runner, start, defaultResponseMode, body.fields())
	}
}

func serveRunRequest(
	ctx kratoshttp.Context,
	runner *apprunner.Runner,
	start time.Time,
	defaultResponseMode string,
	body runRequestFields,
) error {
	runtimeIdentity, ok := runtimeidentity.IdentityFromContext(ctx.Request().Context())
	if !ok {
		return writeRuntimeIdentityMissing(ctx)
	}
	if body.Chat != nil && runtimeIdentity.InvokeFrom == runtimeidentity.InvokeFromWebApp {
		if len(body.ParentMessageID) > 0 {
			if err := json.Unmarshal(body.ParentMessageID, &body.Chat.ParentMessageID); err != nil {
				return writeInvalidParam(ctx, "parent_message_id is invalid")
			}
		}
		if parent := body.Chat.ParentMessageID; parent != nil && uuid.Validate(*parent) != nil {
			return writeInvalidParam(ctx, "parent_message_id is invalid")
		}
	}
	// Dify models both fields with pydantic: inputs has no default and
	// response_mode is a literal, so an absent inputs and a misspelt mode are
	// rejected at the edge rather than guessed at.
	if body.Inputs == nil {
		return writeInvalidParam(ctx, "inputs is required")
	}
	responseMode := defaultResponseMode
	if body.ResponseMode != nil {
		responseMode = *body.ResponseMode
	}
	if responseMode != apprunner.ResponseModeBlocking && responseMode != apprunner.ResponseModeStreaming {
		return writeInvalidParam(ctx, "response_mode must be blocking or streaming")
	}
	recordResponseMode(ctx.Request().Context(), responseMode)
	traceID := resolveTraceID(ctx.Request(), body.TraceID)
	// Unlike trace_id, Dify rejects a malformed trace session outright.
	traceSessionID, err := resolveTraceSessionID(ctx.Request(), body.TraceSessionID)
	if err != nil {
		return writeInvalidParam(ctx, err.Error())
	}
	userID := body.User
	userFrom := runtimeidentity.UserFromEndUser
	if runtimeIdentity.InvokeFrom == runtimeidentity.InvokeFromWebApp {
		userID = runtimeIdentity.UserID
		userFrom = runtimeIdentity.UserFrom
	}
	// Dify's run API requires user; rejecting here beats a workflow
	// failing mid-run on a broken sys.user_id reference.
	if strings.TrimSpace(userID) == "" {
		return writeInvalidParam(ctx, "user is required")
	}
	target := apprunner.WorkflowTarget{
		TenantID:         runtimeIdentity.TenantID,
		AppID:            runtimeIdentity.AppID,
		EnvironmentID:    runtimeIdentity.EnvironmentID,
		DeploymentID:     runtimeIdentity.DeploymentID,
		RevisionID:       runtimeIdentity.RevisionID,
		Generation:       runtimeIdentity.Generation,
		RequestExpiresAt: time.Unix(runtimeIdentity.ExpiresAt, 0).UTC(),
	}
	// Verification already ties a generation and an expiry to a task id.
	taskID := runtimeIdentity.TaskID
	if taskID == "" {
		return writeRuntimeIdentityInvalid(ctx)
	}
	attribution, err := apprunner.NewWorkflowRunAttribution(
		userID,
		userFrom,
		runtimeIdentity.InvokeFrom,
		runtimeIdentity.UserAuthType,
	)
	if err != nil {
		return writeWorkflowError(ctx, http.StatusBadRequest,
			string(apprunner.RunFailureInvalidRequest), "workflow run identity is invalid")
	}
	req := apprunner.WorkflowRunRequest{
		Inputs:         body.Inputs,
		ResponseMode:   responseMode,
		UserID:         userID,
		Files:          body.Files,
		TraceID:        traceID,
		TraceSessionID: traceSessionID,
		TaskID:         taskID,
		Attribution:    attribution,
		Chat:           body.Chat,
	}
	session, err := runner.RunWorkflow(ctx.Request().Context(), target, req)
	if err != nil {
		return writeRunError(ctx, err)
	}
	return serveRun(ctx, newRunDelivery(ctx.Request().Context(), runner.Metrics(), target, responseMode, session, start))
}

func stopWorkflowHandler(runner *apprunner.Runner) kratoshttp.HandlerFunc {
	return func(ctx kratoshttp.Context) error {
		runtimeIdentity, ok := runtimeidentity.IdentityFromContext(ctx.Request().Context())
		if !ok {
			return writeRuntimeIdentityMissing(ctx)
		}
		taskID := strings.TrimSpace(ctx.Vars().Get("task_id"))
		if runtimeIdentity.TaskID != taskID || runtimeIdentity.Generation <= 0 {
			return writeRuntimeIdentityInvalid(ctx)
		}
		target := apprunner.WorkflowTarget{
			TenantID:      runtimeIdentity.TenantID,
			AppID:         runtimeIdentity.AppID,
			EnvironmentID: runtimeIdentity.EnvironmentID,
			DeploymentID:  runtimeIdentity.DeploymentID,
			RevisionID:    runtimeIdentity.RevisionID,
			Generation:    runtimeIdentity.Generation,
		}
		if err := runner.CancelWorkflow(target, taskID); err != nil {
			return writeRunError(ctx, err)
		}
		return ctx.JSON(http.StatusOK, map[string]string{"result": "success"})
	}
}

// capRequestBody reads the body itself instead of leaving the cap to Bind's
// decoder: kratos's DefaultRequestDecoder turns a read error into a plain 400 by
// string, discarding the *http.MaxBytesError type errors.As needs to tell "too
// large" apart from "malformed".
func capRequestBody(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, requestBodyMaxBytes)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	r.Body = io.NopCloser(bytes.NewReader(data))
	return nil
}

func bindRunBody(ctx kratoshttp.Context, body any) error {
	if err := capRequestBody(ctx.Response(), ctx.Request()); err != nil {
		return err
	}
	return ctx.Bind(body)
}

func writeBindError(ctx kratoshttp.Context, err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return writeWorkflowError(ctx, http.StatusRequestEntityTooLarge,
			"request_too_large", requestTooLargeMessage)
	}
	return writeWorkflowError(ctx, http.StatusBadRequest, "invalid_request", invalidRequestMessage)
}
