package apprunner

import (
	"context"
	"sort"
	"sync"
	"testing"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/app-runner-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
	"github.com/stretchr/testify/require"
)

type fakeReconcileCall struct {
	appliedAssignmentRevision int64
	appliedRuntimePolicy      *appdeploy.RuntimePolicy
	results                   enterpriseclient.RunnerReceiptBatch
	observed                  []enterpriseclient.ServingObservation
}

type fakeControlPlane struct {
	mu sync.Mutex

	assignments        []enterpriseclient.DeploymentAssignment
	assignmentRevision int64
	runtimePolicy      appdeploy.RuntimePolicy
	directive          enterpriseclient.ReconcileDirective
	reconcileErr       error
	reconciles         []fakeReconcileCall
	beforeReconcile    func(int64, enterpriseclient.RunnerReceiptBatch)
	acceptResults      func(enterpriseclient.AppliedRunnerState) bool

	bundles     map[string]enterpriseclient.RevisionBundle
	fetchErrs   map[string]error
	fetches     []enterpriseclient.AssignedRevisionRef
	beforeFetch func(enterpriseclient.AssignedRevisionRef)

	secrets              enterpriseclient.RunSecrets
	resolveSecretsErr    error
	beforeResolveSecrets func(enterpriseclient.AssignedRevisionRef)
	secretResolutions    []enterpriseclient.AssignedRevisionRef

	beginRunContext *enterpriseclient.RunFileContext
	beginRunChat    *enterpriseclient.ChatTurnContext
	beginRunErr     error
	beginRuns       []enterpriseclient.BeginRunRequest

	commitChatErrs   []error
	commitChatErr    error
	commitChatTurns  []enterpriseclient.CommitChatTurnRequest
	onCommitChatTurn func()
}

func newFakeControlPlane() *fakeControlPlane {
	return &fakeControlPlane{
		assignmentRevision: 1,
		runtimePolicy: appdeploy.RuntimePolicy{
			WorkflowMaxExecutionTime: 20 * time.Minute,
		},
		bundles:   make(map[string]enterpriseclient.RevisionBundle),
		fetchErrs: make(map[string]error),
	}
}

func (c *fakeControlPlane) Reconcile(
	_ context.Context,
	applied enterpriseclient.AppliedRunnerState,
	results enterpriseclient.RunnerReceiptBatch,
) (enterpriseclient.ReconcileResponse, error) {
	if c.beforeReconcile != nil {
		c.beforeReconcile(applied.AssignmentRevision, results)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reconciles = append(c.reconciles, fakeReconcileCall{
		appliedAssignmentRevision: applied.AssignmentRevision,
		appliedRuntimePolicy:      applied.RuntimePolicy,
		results:                   cloneReceiptBatch(results),
		observed:                  append([]enterpriseclient.ServingObservation(nil), applied.Observed...),
	})
	if c.reconcileErr != nil {
		return enterpriseclient.ReconcileResponse{}, c.reconcileErr
	}
	resultsAccepted := true
	if c.acceptResults != nil {
		resultsAccepted = c.acceptResults(applied)
	}
	if c.directive == enterpriseclient.ReconcileDirectiveDrain {
		return enterpriseclient.ReconcileResponse{
			ServerTime:           time.Now().UTC(),
			RuntimePolicy:        c.runtimePolicy,
			ReceiptsAcknowledged: resultsAccepted,
			Directive:            enterpriseclient.ReconcileDirectiveDrain,
		}, nil
	}
	return enterpriseclient.ReconcileResponse{
		ServerTime:           time.Now().UTC(),
		RuntimePolicy:        c.runtimePolicy,
		ReceiptsAcknowledged: resultsAccepted,
		Directive:            enterpriseclient.ReconcileDirectiveApply,
		Assignments: enterpriseclient.DesiredAssignments{
			AssignmentRevision: c.assignmentRevision,
			Deployments:        append([]enterpriseclient.DeploymentAssignment(nil), c.assignments...),
		},
	}, nil
}

func cloneReceiptBatch(results enterpriseclient.RunnerReceiptBatch) enterpriseclient.RunnerReceiptBatch {
	return enterpriseclient.RunnerReceiptBatch{
		Preparations: append([]enterpriseclient.PreparationReceipt(nil), results.Preparations...),
	}
}

func (c *fakeControlPlane) FetchRevisionBundle(
	_ context.Context,
	revision enterpriseclient.AssignedRevisionRef,
) (enterpriseclient.RevisionBundle, error) {
	if c.beforeFetch != nil {
		c.beforeFetch(revision)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fetches = append(c.fetches, revision)
	if err := c.fetchErrs[revision.RevisionID]; err != nil {
		return enterpriseclient.RevisionBundle{}, err
	}
	if bundle, ok := c.bundles[revision.RevisionID]; ok {
		return bundle, nil
	}
	return enterpriseclient.RevisionBundle{
		TenantID:        revision.TenantID,
		AppID:           revision.AppID,
		EnvironmentID:   revision.EnvironmentID,
		DeploymentID:    revision.DeploymentID,
		RevisionID:      revision.RevisionID,
		SourceVersionID: "77777777-7777-4777-8777-777777777777",
		SourceVersion:   "test-version",
		Kind:            appdeploy.KindWorkflow,
		DSL:             []byte(testDebugYAML()),
	}, nil
}

func (c *fakeControlPlane) ResolveRevisionSecrets(
	_ context.Context,
	revision enterpriseclient.AssignedRevisionRef,
) (enterpriseclient.RunSecrets, error) {
	if c.beforeResolveSecrets != nil {
		c.beforeResolveSecrets(revision)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.secretResolutions = append(c.secretResolutions, revision)
	return c.secrets, c.resolveSecretsErr
}

func (c *fakeControlPlane) BeginRun(
	_ context.Context,
	request enterpriseclient.BeginRunRequest,
) (*enterpriseclient.RunAdmission, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.beginRuns = append(c.beginRuns, request)
	if c.beginRunErr != nil {
		return nil, c.beginRunErr
	}
	chat := c.beginRunChat
	if chat == nil && request.Chat != nil {
		chat = &enterpriseclient.ChatTurnContext{
			ConversationID: "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
			MessageID:      "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
			DialogueCount:  1,
		}
	}
	if c.beginRunContext != nil {
		return &enterpriseclient.RunAdmission{Files: *c.beginRunContext, Chat: chat}, nil
	}
	files := make([]enterpriseclient.RunFile, len(request.Files))
	for i, ref := range request.Files {
		files[i] = enterpriseclient.RunFile{
			ID:        ref.ID,
			Kind:      ref.Kind,
			Name:      "test.txt",
			Extension: ".txt",
			MIMEType:  "text/plain",
			Size:      5,
		}
	}
	return &enterpriseclient.RunAdmission{
		Files: enterpriseclient.RunFileContext{
			Grant:         "grant-token",
			ExpiresAt:     time.Now().UTC().Add(time.Hour),
			Limits:        enterpriseclient.RunFileLimits{FileSizeLimit: 15},
			ProduceLimits: enterpriseclient.RunProduceLimits{MaxOutputFiles: 50},
			Files:         files,
		},
		Chat: chat,
	}, nil
}

func (c *fakeControlPlane) CommitChatTurn(
	_ context.Context,
	request enterpriseclient.CommitChatTurnRequest,
) error {
	if c.onCommitChatTurn != nil {
		c.onCommitChatTurn()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.commitChatTurns = append(c.commitChatTurns, request)
	if len(c.commitChatErrs) == 0 {
		return c.commitChatErr
	}
	err := c.commitChatErrs[0]
	c.commitChatErrs = c.commitChatErrs[1:]
	return err
}

func (c *fakeControlPlane) commitChatTurnsSnapshot() []enterpriseclient.CommitChatTurnRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]enterpriseclient.CommitChatTurnRequest(nil), c.commitChatTurns...)
}

func (c *fakeControlPlane) reconcileAt(index int) fakeReconcileCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reconciles[index]
}

func (c *fakeControlPlane) fetchCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.fetches)
}

func (c *fakeControlPlane) fetchedRevisionIDs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	revisionIDs := make([]string, 0, len(c.fetches))
	for _, fetch := range c.fetches {
		revisionIDs = append(revisionIDs, fetch.RevisionID)
	}
	sort.Strings(revisionIDs)
	return revisionIDs
}

func (c *fakeControlPlane) secretResolutionsSnapshot() []enterpriseclient.AssignedRevisionRef {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]enterpriseclient.AssignedRevisionRef(nil), c.secretResolutions...)
}

func newStartedTestRunner(t *testing.T) (*Runner, func()) {
	t.Helper()
	return newStartedTestRunnerWithConfig(t, testRunnerConfig(t))
}

func newStartedTestRunnerWithConfig(t *testing.T, cfg *conf.Server) (*Runner, func()) {
	t.Helper()
	runner, err := newRunner(cfg, testRunnerLogger(), newFakeControlPlane())
	require.NoError(t, err)
	runner.runtimePolicy.Store(&appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: 20 * time.Minute})
	ctx, cancel := context.WithCancel(t.Context())
	runner.mu.Lock()
	runner.backgroundCtx = ctx
	runner.backgroundCancel = cancel
	runner.runnerID = "runner-test"
	runner.mu.Unlock()
	require.NoError(t, runner.workers.Start(ctx))
	return runner, func() {
		cancel()
		runner.runSecrets.stop()
		runner.workers.Stop()
	}
}
