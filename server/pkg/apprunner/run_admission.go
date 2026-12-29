package apprunner

import (
	"context"
	"errors"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

// runAdmission is what one BeginRun bought the run: the file grant it may use
// and, for a chat turn, the conversation state it runs against.
type runAdmission struct {
	// fileContext is nil only for a debug run, the one run the control plane
	// never admits; the worker then runs grantless.
	fileContext *worker.RunFiles
	chat        *worker.ChatTurn
	// sysFiles is what survives of the request's system files, and is what the
	// worker runs on: a revision that turns uploads off keeps none of them.
	sysFiles []any
}

// admitRun asserts the run's principal against the control plane before any SSE
// byte leaves: a run that named files either owns them all or fails with the 4xx
// here, the grant it gets back is the worker's only file credential for the rest
// of the run, and a chat turn gets its conversation opened in the same call.
func (r *Runner) admitRun(
	ctx context.Context,
	target WorkflowTarget,
	prepared PreparedRevision,
	req WorkflowRunRequest,
	maxExecutionTime time.Duration,
) (runAdmission, error) {
	sysFiles := admittedSystemFiles(prepared.FilePolicy, req.Files)
	refs := make([]enterpriseclient.RunFileRef, 0)
	seen := make(map[string]struct{})
	if err := collectRunFiles(req.Inputs, &refs, seen); err != nil {
		return runAdmission{}, err
	}
	if err := collectRunFiles(sysFiles, &refs, seen); err != nil {
		return runAdmission{}, err
	}
	if req.Attribution.invokeFrom == runtimeidentity.InvokeFromDebugger {
		if len(refs) > 0 {
			return runAdmission{}, newRunError(RunFailureInvalidRequest, "debug runs do not support workflow files", nil)
		}
		if req.Chat != nil {
			return runAdmission{}, newRunError(RunFailureInvalidRequest, "debug runs do not support chat", nil)
		}
		return runAdmission{sysFiles: sysFiles}, nil
	}
	principal, err := req.Attribution.runPrincipal()
	if err != nil {
		return runAdmission{}, err
	}
	claims, err := claimRunFiles(prepared.FilePolicy, req.Inputs, sysFiles)
	if err != nil {
		return runAdmission{}, err
	}
	admitted, err := r.controlPlane.BeginRun(ctx, enterpriseclient.BeginRunRequest{
		Revision: enterpriseclient.AssignedRevisionRef{
			TenantID:      target.TenantID,
			AppID:         target.AppID,
			EnvironmentID: target.EnvironmentID,
			DeploymentID:  target.DeploymentID,
			RevisionID:    target.RevisionID,
			Generation:    target.Generation,
		},
		Principal: principal,
		Files:     refs,
		Deadline:  time.Now().Add(maxExecutionTime),
		Chat:      beginRunChat(req),
	})
	if err != nil {
		return runAdmission{}, r.runAdmissionError(target, err, req.Chat != nil)
	}
	admission := runAdmission{
		fileContext: workerFileContext(admitted.Files),
		chat:        workerChatTurn(admitted.Chat, req),
		sysFiles:    sysFiles,
	}
	if err := checkStoredRunFiles(claims, admitted.Files, strictFileTypes(prepared, req)); err != nil {
		return admission, err
	}
	return admission, nil
}

// admittedSystemFiles drops the run's system files when the revision froze a
// policy that turns uploads off, the way dify's file config leaves a run with
// no system files at all. A file input variable is configured on its own and
// is untouched by this. See api/core/app/apps/advanced_chat/app_generator.py.
func admittedSystemFiles(policy *appdeploy.FilePolicy, files []any) []any {
	if policy != nil && !policy.Enabled {
		return nil
	}
	return files
}

func (r *Runner) runAdmissionError(target WorkflowTarget, err error, chat bool) error {
	var beginErr *enterpriseclient.BeginRunError
	if errors.As(err, &beginErr) {
		switch beginErr.Kind {
		case enterpriseclient.BeginRunInvalidArgument:
			message := "workflow file is invalid"
			if chat {
				message = "chat turn is invalid"
			}
			return newRunError(RunFailureInvalidRequest, message, err)
		case enterpriseclient.BeginRunNotFound:
			message := "workflow file was not found"
			if chat {
				message = "conversation was not found"
			}
			return newRunError(RunFailureNotFound, message, err)
		case enterpriseclient.BeginRunRevisionRetired:
			return r.runtimeFailure(
				RunFailureServiceNotReady,
				"deployment changed; retry against the current deployment",
				target,
				FailureStageWorkflowExecute,
				err,
			)
		}
	}
	message := "run admission is temporarily unavailable"
	if chat {
		message = "conversation service is temporarily unavailable"
	}
	return r.runtimeFailure(RunFailureServiceNotReady, message, target, FailureStageWorkflowExecute, err)
}

func workerFileContext(fileContext enterpriseclient.RunFileContext) *worker.RunFiles {
	result := &worker.RunFiles{
		Grant: fileContext.Grant,
		Limits: worker.FileLimits{
			FileSizeLimit:           fileContext.Limits.FileSizeLimit,
			ImageFileSizeLimit:      fileContext.Limits.ImageFileSizeLimit,
			AudioFileSizeLimit:      fileContext.Limits.AudioFileSizeLimit,
			VideoFileSizeLimit:      fileContext.Limits.VideoFileSizeLimit,
			WorkflowFileUploadLimit: fileContext.Limits.WorkflowFileUploadLimit,
			BatchCountLimit:         fileContext.Limits.BatchCountLimit,
		},
		ProduceLimits: worker.ProduceLimits{MaxOutputFiles: fileContext.ProduceLimits.MaxOutputFiles},
	}
	if !fileContext.ExpiresAt.IsZero() {
		result.ExpiresAt = fileContext.ExpiresAt.Unix()
	}
	for _, file := range fileContext.Files {
		result.Files = append(result.Files, worker.RunFile{
			ID:        file.ID,
			Kind:      file.Kind,
			Name:      file.Name,
			Extension: file.Extension,
			MIMEType:  file.MIMEType,
			Size:      file.Size,
		})
	}
	return result
}
