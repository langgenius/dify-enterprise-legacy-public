package apprunner

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

const debugWorkflowMaxExecutionTime = 20 * time.Minute

var (
	errDebugRevisionUnassigned = errors.New("debug revision is not assigned")
	errDebugRunAdmission       = errors.New("debug control plane cannot admit run files")
)

type localControlPlane struct {
	mu                 sync.Mutex
	assignmentRevision int64
	deployments        map[string]debugDeployment
	runtimePolicy      appdeploy.RuntimePolicy
}

type debugDeployment struct {
	generation int64
	bundle     enterpriseclient.RevisionBundle
	secrets    enterpriseclient.RunSecrets
}

func newLocalControlPlane() *localControlPlane {
	return &localControlPlane{
		deployments: make(map[string]debugDeployment),
		runtimePolicy: appdeploy.RuntimePolicy{
			WorkflowMaxExecutionTime:  debugWorkflowMaxExecutionTime,
			WorkflowMaxExecutionSteps: appdeploy.DefaultWorkflowMaxExecutionSteps,
		},
	}
}

func (c *localControlPlane) put(bundle enterpriseclient.RevisionBundle, secrets enterpriseclient.RunSecrets) {
	c.mu.Lock()
	defer c.mu.Unlock()
	generation := c.deployments[bundle.DeploymentID].generation + 1
	c.assignmentRevision++
	c.deployments[bundle.DeploymentID] = debugDeployment{
		generation: generation,
		bundle:     bundle,
		secrets:    secrets,
	}
}

func (c *localControlPlane) remove(deploymentID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.deployments[deploymentID]; !ok {
		return
	}
	delete(c.deployments, deploymentID)
	c.assignmentRevision++
}

func (c *localControlPlane) removeIfRevision(deploymentID, revisionID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	deployment, ok := c.deployments[deploymentID]
	if !ok || deployment.bundle.RevisionID != revisionID {
		return
	}
	delete(c.deployments, deploymentID)
	c.assignmentRevision++
}

func (c *localControlPlane) Reconcile(
	_ context.Context,
	_ enterpriseclient.AppliedRunnerState,
	_ enterpriseclient.RunnerReceiptBatch,
) (enterpriseclient.ReconcileResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	deploymentIDs := make([]string, 0, len(c.deployments))
	for deploymentID := range c.deployments {
		deploymentIDs = append(deploymentIDs, deploymentID)
	}
	sort.Strings(deploymentIDs)
	assignments := make([]enterpriseclient.DeploymentAssignment, 0, len(deploymentIDs))
	for _, deploymentID := range deploymentIDs {
		deployment := c.deployments[deploymentID]
		assignments = append(assignments, enterpriseclient.DeploymentAssignment{
			TenantID:          deployment.bundle.TenantID,
			AppID:             deployment.bundle.AppID,
			EnvironmentID:     deployment.bundle.EnvironmentID,
			DeploymentID:      deploymentID,
			ControlGeneration: deployment.generation,
			Serving: &enterpriseclient.RevisionAssignment{
				RevisionID: deployment.bundle.RevisionID,
				Generation: deployment.generation,
			},
		})
	}
	return enterpriseclient.ReconcileResponse{
		ServerTime:           time.Now().UTC(),
		RuntimePolicy:        c.runtimePolicy,
		ReceiptsAcknowledged: true,
		Directive:            enterpriseclient.ReconcileDirectiveApply,
		Assignments: enterpriseclient.DesiredAssignments{
			AssignmentRevision: c.assignmentRevision,
			Deployments:        assignments,
		},
	}, nil
}

func (c *localControlPlane) FetchRevisionBundle(
	_ context.Context,
	revision enterpriseclient.AssignedRevisionRef,
) (enterpriseclient.RevisionBundle, error) {
	deployment, err := c.assigned(revision)
	if err != nil {
		return enterpriseclient.RevisionBundle{}, err
	}
	return deployment.bundle, nil
}

func (c *localControlPlane) ResolveRevisionSecrets(
	_ context.Context,
	revision enterpriseclient.AssignedRevisionRef,
) (enterpriseclient.RunSecrets, error) {
	deployment, err := c.assigned(revision)
	if err != nil {
		return enterpriseclient.RunSecrets{}, err
	}
	return deployment.secrets, nil
}

func (c *localControlPlane) BeginRun(
	_ context.Context,
	_ enterpriseclient.BeginRunRequest,
) (*enterpriseclient.RunAdmission, error) {
	return nil, errDebugRunAdmission
}

func (c *localControlPlane) CommitChatTurn(
	_ context.Context,
	_ enterpriseclient.CommitChatTurnRequest,
) error {
	return errDebugRunAdmission
}

func (c *localControlPlane) assigned(revision enterpriseclient.AssignedRevisionRef) (debugDeployment, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	deployment, ok := c.deployments[revision.DeploymentID]
	if !ok || deployment.bundle.RevisionID != revision.RevisionID {
		return debugDeployment{}, errDebugRevisionUnassigned
	}
	return deployment, nil
}
