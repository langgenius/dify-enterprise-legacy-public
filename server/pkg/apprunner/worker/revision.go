package worker

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

const workerUnloadTimeout = 5 * time.Second

type LoadFailureError struct {
	Kind  appdeploy.PreparationFailureKind
	Cause error
}

func NewLoadFailure(kind appdeploy.PreparationFailureKind, cause error) *LoadFailureError {
	return &LoadFailureError{Kind: kind, Cause: cause}
}

func (e *LoadFailureError) Error() string {
	if e == nil || e.Cause == nil {
		return "revision load failed"
	}
	return e.Cause.Error()
}

func (e *LoadFailureError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func LoadFailureKindOf(err error) (appdeploy.PreparationFailureKind, bool) {
	var target *LoadFailureError
	if !errors.As(err, &target) || target == nil {
		return "", false
	}
	return target.Kind, true
}

func condemnsRevision(err error) bool {
	return errors.Is(err, errLoadRejected) || errors.Is(err, errLocalFrame)
}

func loadTransportFailure(err error) *LoadFailureError {
	switch {
	case errors.Is(err, errFrameTooLarge):
		return NewLoadFailure(appdeploy.PreparationFailureInputInvalid, err)
	case errors.Is(err, errLocalFrame):
		return NewLoadFailure(appdeploy.PreparationFailureInternal, err)
	default:
		return NewLoadFailure(appdeploy.PreparationFailureRuntimeUnavailable, err)
	}
}

type LoadCredentialSlot struct {
	ProviderID string                   `json:"provider_id"`
	Category   appdeploy.PluginCategory `json:"category"`
}

type LoadEnv struct {
	// TemplateID scopes the value to the workflow tool template that froze it,
	// and is empty for the deployed workflow itself.
	TemplateID             string `json:"template_id,omitempty"`
	Key                    string `json:"key"`
	Value                  string `json:"value"`
	ValueType              string `json:"value_type"`
	PluginUniqueIdentifier string `json:"plugin_unique_identifier,omitempty"`
}

type TemplateSecretEnvName struct {
	TemplateID string `json:"template_id"`
	Key        string `json:"key"`
}

type LoadPlan struct {
	CredentialSlots        []LoadCredentialSlot    `json:"credential_slots"`
	EnvVars                []LoadEnv               `json:"env_vars"`
	SecretEnvNames         []string                `json:"secret_env_names"`
	TemplateSecretEnvNames []TemplateSecretEnvName `json:"template_secret_env_names"`
}

// WorkflowTemplateRef is one workflow this revision's tool nodes may call,
// paired with the file its DSL was materialized into beside the root DSL.
type WorkflowTemplateRef struct {
	ID               string `json:"id"`
	SourceAppID      string `json:"source_app_id"`
	SourceAppName    string `json:"source_app_name"`
	SourceWorkflowID string `json:"source_workflow_id"`
	SourceVersion    string `json:"source_version"`
	DSLPath          string `json:"dsl_path"`
}

type LoadedRevision struct {
	Kind            appdeploy.Kind
	AppID           string
	AppName         string
	EnvironmentID   string
	SourceVersionID string
	SourceVersion   string
	RevisionID      string
	TenantID        string
	WorkspaceName   string
	DeploymentID    string
	Generation      int64
	DSLPath         string
	LoadPlan        LoadPlan
	// WorkflowTemplates and WorkflowToolBindings say which workflows the worker must plan
	// alongside the root DSL, and which tool node the control plane bound to which of them.
	WorkflowTemplates    []WorkflowTemplateRef
	WorkflowToolBindings []appdeploy.WorkflowToolBinding
}

type RevisionRejection struct {
	DeploymentID string
	RevisionID   string
	Generation   int64
	Err          error
}

type revisionRejectionKey struct {
	deploymentID string
	revisionID   string
	generation   int64
}

func newRevisionRejection(loadedRevision LoadedRevision, err error) RevisionRejection {
	return RevisionRejection{
		DeploymentID: loadedRevision.DeploymentID,
		RevisionID:   loadedRevision.RevisionID,
		Generation:   loadedRevision.Generation,
		Err:          err,
	}
}

func (p *Pool) RevisionRejectionWake() <-chan struct{} {
	return p.rejectionWake
}

// DrainRevisionRejections takes every pending rejection, in no particular order.
func (p *Pool) DrainRevisionRejections() []RevisionRejection {
	p.rejectionsMu.Lock()
	defer p.rejectionsMu.Unlock()
	drained := slices.Collect(maps.Values(p.rejections))
	clear(p.rejections)
	return drained
}

func (p *Pool) reportRevisionRejection(rejection RevisionRejection) {
	p.rejectionsMu.Lock()
	p.rejections[revisionRejectionKey{
		deploymentID: rejection.DeploymentID,
		revisionID:   rejection.RevisionID,
		generation:   rejection.Generation,
	}] = rejection
	p.rejectionsMu.Unlock()
	select {
	case p.rejectionWake <- struct{}{}:
	default:
	}
}

// LoadRevision replicates a revision across every worker. One worker accepting it
// is enough to serve it; the ones that failed transport replay it when they
// recover. A single explicit refusal condemns the revision everywhere.
func (p *Pool) LoadRevision(ctx context.Context, loadedRevision LoadedRevision) error {
	if loadedRevision.RevisionID == "" {
		return fmt.Errorf("revision_id is required")
	}
	if err := p.lifecycle.admit(); err != nil {
		return err
	}
	opCtx, cancel := p.lifecycle.withCancellation(ctx)
	defer cancel()
	if err := opCtx.Err(); err != nil {
		return err
	}
	var wg sync.WaitGroup
	workers := p.publishedWorkers()
	errCh := make(chan error, len(workers))
	for _, worker := range workers {
		wg.Go(func() {
			if err := loadRevisionOnWorker(opCtx, worker, loadedRevision); err != nil {
				errCh <- fmt.Errorf("load revision on worker %d: %w", worker.id, err)
			}
		})
	}
	wg.Wait()
	close(errCh)
	var rejections, transport []error
	for err := range errCh {
		if condemnsRevision(err) {
			rejections = append(rejections, err)
			continue
		}
		transport = append(transport, err)
	}
	if len(rejections) > 0 {
		p.UnloadRevision(loadedRevision.RevisionID)
		return errors.Join(rejections...)
	}
	if len(transport) == len(workers) {
		return errors.Join(transport...)
	}
	return nil
}

func loadRevisionOnWorker(ctx context.Context, w *worker, loadedRevision LoadedRevision) error {
	reply := make(chan error, 1)
	return askWorker(ctx, w, loadCommand{loadedRevision: loadedRevision, reply: reply}, reply)
}

func (p *Pool) UnloadRevision(revisionID string) {
	ctx := p.lifecycle.context()
	if ctx == nil {
		return
	}
	var wg sync.WaitGroup
	for _, worker := range p.publishedWorkers() {
		wg.Go(func() {
			reply := make(chan error, 1)
			_ = askWorker(ctx, worker, unloadCommand{revisionID: revisionID, reply: reply}, reply)
		})
	}
	wg.Wait()
}

func askWorker(ctx context.Context, w *worker, command workerCommand, reply <-chan error) error {
	select {
	case w.commands <- command:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-reply:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
