package apprunner

import (
	"context"
	"errors"
	"strings"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
)

type DebugRunner struct {
	*Runner
	plane *localControlPlane
}

func (r *DebugRunner) StartDebug(ctx context.Context) error {
	return r.Start(ctx, "debug")
}

func (r *DebugRunner) DebugRevisions() DebugRevisionsResponse {
	states := r.registry.debugStates()
	deployments := make([]DebugRevisionSummary, 0, len(states))
	for _, state := range states {
		sourceVersionID := ""
		if state.Prepared != nil {
			sourceVersionID = state.Prepared.SourceVersionID
		}
		deployments = append(deployments, DebugRevisionSummary{
			DeploymentID:    state.DeploymentID,
			RevisionID:      state.RevisionID,
			TenantID:        state.TenantID,
			AppID:           state.AppID,
			EnvironmentID:   state.EnvironmentID,
			SourceVersionID: sourceVersionID,
			Status:          string(state.State),
			Loaded:          state.Prepared != nil && state.State == RevisionReady,
		})
	}
	return DebugRevisionsResponse{Revisions: deployments}
}

func (r *DebugRunner) DebugRevision(revisionID string) (RevisionDebugState, bool) {
	revisionID = strings.TrimSpace(revisionID)
	if revisionID == "" {
		return RevisionDebugState{}, false
	}
	for _, state := range r.registry.debugStates() {
		if state.RevisionID == revisionID && state.Prepared != nil {
			return state, true
		}
	}
	return RevisionDebugState{}, false
}

// A debug run has no gateway-issued request identity, so it stamps its own
// expiry to keep the registry's admission rule unconditional; it checks nothing.
func (r *DebugRunner) DebugRunTarget(revisionID string) (WorkflowTarget, bool) {
	state, ok := r.DebugRevision(revisionID)
	if !ok {
		return WorkflowTarget{}, false
	}
	return WorkflowTarget{
		TenantID:         state.TenantID,
		AppID:            state.AppID,
		EnvironmentID:    state.EnvironmentID,
		DeploymentID:     state.DeploymentID,
		RevisionID:       state.RevisionID,
		Generation:       state.Generation,
		RequestExpiresAt: r.registry.now().Add(runtimeidentity.RequestIdentityLifetime),
	}, true
}

func (r *DebugRunner) RunDebugWorkflow(
	ctx context.Context,
	target WorkflowTarget,
	req WorkflowRunRequest,
) (*RunSession, error) {
	if strings.TrimSpace(req.UserID) == "" {
		req.UserID = "debug"
	}
	attribution, err := NewWorkflowRunAttribution(
		req.UserID,
		runtimeidentity.UserFromAccount,
		runtimeidentity.InvokeFromDebugger,
		"",
	)
	if err != nil {
		return nil, newRunError(RunFailureInvalidRequest, "workflow run identity is invalid", err)
	}
	req.Attribution = attribution
	req.TaskID = worker.NewTransportID("task")
	return r.RunWorkflow(ctx, target, req)
}

func (r *DebugRunner) DebugLoad(ctx context.Context, req DebugLoadRequest) (DebugRevisionsResponse, error) {
	spec, err := parseDebugLoadRequest(req)
	if err != nil {
		return DebugRevisionsResponse{}, err
	}

	r.logger.Info("apprunner debug load requested",
		"deployment_id", spec.bundle.DeploymentID,
		"source_version_id", spec.bundle.SourceVersionID,
		"revision_id", spec.bundle.RevisionID,
		"reason", spec.reason,
	)

	r.plane.put(spec.bundle, spec.secrets)
	// A reconcile covers every assigned deployment, so its error may belong to
	// another one; this revision's own registry state is the verdict.
	err = r.controller.reconcileNow(ctx)
	state, ok := r.registry.revisionDebugState(spec.bundle.DeploymentID, spec.bundle.RevisionID)
	if ok && state.State == RevisionReady {
		return r.DebugRevisions(), nil
	}
	r.dropDebugDeployment(ctx, spec.bundle.DeploymentID, spec.bundle.RevisionID)
	switch {
	case err != nil:
		return DebugRevisionsResponse{}, err
	case ok && state.Failure != nil:
		return DebugRevisionsResponse{}, r.runtimeFailure(
			RunFailureServiceNotReady,
			"revision failed to load",
			WorkflowTarget{DeploymentID: spec.bundle.DeploymentID, RevisionID: spec.bundle.RevisionID},
			state.Failure.Stage,
			errors.New(state.Failure.Message),
		)
	default:
		return DebugRevisionsResponse{}, newRunError(
			RunFailureServiceNotReady, "debug revision was superseded before it loaded", nil)
	}
}

func (r *DebugRunner) DebugUnload(ctx context.Context, req DebugUnloadRequest) (DebugRevisionsResponse, error) {
	deploymentID := strings.TrimSpace(req.DeploymentID)
	if deploymentID == "" {
		return DebugRevisionsResponse{}, newRunError(RunFailureInvalidRequest, "deployment_id is required", nil)
	}
	if r.registry.hasInflightRuns(deploymentID) {
		return DebugRevisionsResponse{}, newRunError(RunFailureServiceNotReady, "deployment has inflight requests", nil)
	}
	r.logger.Info("apprunner debug unload requested",
		"deployment_id", deploymentID,
		"reason", strings.TrimSpace(req.Reason),
	)
	r.plane.remove(deploymentID)
	if err := r.controller.reconcileNow(ctx); err != nil {
		return DebugRevisionsResponse{}, err
	}
	return r.DebugRevisions(), nil
}

// The cleanup reconcile outlives the request context: the desired state is
// already gone, so a cancelled caller would leave the failed revision behind.
func (r *DebugRunner) dropDebugDeployment(ctx context.Context, deploymentID string, revisionID string) {
	r.plane.removeIfRevision(deploymentID, revisionID)
	if err := r.controller.reconcileNow(context.WithoutCancel(ctx)); err != nil {
		r.logger.Warn("apprunner debug load cleanup failed", "deployment_id", deploymentID, "error", err)
	}
}
