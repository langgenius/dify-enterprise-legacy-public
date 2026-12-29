package apprunner

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/util/workerpool"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

func (r *Runner) loadRevisions(ctx context.Context, revisions []revisionLoad) (err error) {
	if len(revisions) == 0 {
		return nil
	}
	ctx, span := r.startRuntimeSpan(
		ctx,
		"apprunner.loadRevisions",
		trace.WithAttributes(attribute.Int("apprunner.revision_count", len(revisions))),
	)
	defer func() {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "load revisions failed")
		}
		span.End()
	}()

	// Each goroutine writes only its own index, so the slice needs no lock.
	errs := make([]error, len(revisions))
	group := workerpool.New(int(r.config.GetRuntime().GetMaxParallelLoads()))
	for i, revision := range revisions {
		group.Go(func() error {
			errs[i] = r.loadRevisionReporting(ctx, revision)
			return nil
		})
	}
	_ = group.Wait()
	return errors.Join(errs...)
}

func (load revisionLoad) successReport() *enterpriseclient.PreparationReceipt {
	if !load.preparing {
		return nil
	}
	return &enterpriseclient.PreparationReceipt{Revision: load.revision}
}

func (r *Runner) loadRevisionReporting(ctx context.Context, load revisionLoad) error {
	report, err := r.loadRevision(ctx, load)
	if report == nil {
		return err
	}
	r.registry.QueuePreparationReceipt(*report)
	r.controller.Request()
	return err
}

func (r *Runner) loadRevision(ctx context.Context, load revisionLoad) (report *enterpriseclient.PreparationReceipt, err error) {
	revision := load.revision
	deploymentID := revision.DeploymentID
	revisionID := revision.RevisionID
	startedAt := time.Now()
	ctx, span := r.startRuntimeSpan(
		ctx,
		"apprunner.loadRevision",
		trace.WithAttributes(
			attribute.String("apprunner.deployment_id", deploymentID),
			attribute.String("apprunner.revision_id", revisionID),
		),
	)
	defer func() {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "load revision failed")
		}
		span.End()
	}()

	shouldLoad, err := r.registry.BeginLoad(deploymentID, revisionID, revision.Generation)
	if err != nil {
		if errors.Is(err, errObsoleteLoad) {
			return nil, nil
		}
		return r.failLoad(ctx, load, FailureStageReconcile, startedAt, err)
	}
	if !shouldLoad {
		if err := r.runSecrets.rebind(revision); err != nil {
			return r.failLoad(ctx, load, FailureStageSecretPrepare, startedAt, err)
		}
		return load.successReport(), nil
	}

	loadedRevision, filePolicy, err := r.fetchLoadedRevision(ctx, revision)
	if err != nil {
		stage := FailureStageBundleFetch
		if errors.Is(err, errDSLWriteFailed) {
			stage = FailureStageDSLMaterialize
		}
		return r.failLoad(ctx, load, stage, startedAt, err)
	}
	bundleRevision := enterpriseclient.AssignedRevisionRef{
		TenantID:      loadedRevision.TenantID,
		AppID:         loadedRevision.AppID,
		EnvironmentID: loadedRevision.EnvironmentID,
		DeploymentID:  loadedRevision.DeploymentID,
		RevisionID:    loadedRevision.RevisionID,
	}
	if revisionIdentity(bundleRevision) != revisionIdentity(revision) {
		return r.failLoad(ctx, load, FailureStageBundleFetch, startedAt,
			worker.NewLoadFailure(appdeploy.PreparationFailureInternal, errors.New("runtime bundle identity mismatch")))
	}
	if err := r.startRunSecretsRefresh(ctx, revision, loadedRevision); err != nil {
		return r.failLoad(ctx, load, FailureStageSecretPrepare, startedAt, err)
	}
	if err := r.workers.LoadRevision(ctx, loadedRevision); err != nil {
		return r.failLoad(ctx, load, FailureStageGraphonLoad, startedAt, err)
	}
	if err := r.registry.CommitLoaded(deploymentID, revisionID, revision.Generation, PreparedRevision{
		Kind:            loadedRevision.Kind,
		AppName:         loadedRevision.AppName,
		WorkspaceName:   loadedRevision.WorkspaceName,
		SourceVersionID: loadedRevision.SourceVersionID,
		SourceVersion:   loadedRevision.SourceVersion,
		DSLPath:         loadedRevision.DSLPath,
		PreparedAt:      time.Now().UTC(),
		FilePolicy:      filePolicy,
	}); err != nil {
		if errors.Is(err, errObsoleteLoad) {
			r.unloadRevision(revisionID)
			return nil, nil
		}
		return r.failLoad(ctx, load, FailureStageReconcile, startedAt, err)
	}
	r.metrics.ObserveRevisionLoad(ctx, time.Since(startedAt), nil)
	return load.successReport(), nil
}

func (r *Runner) failLoad(
	ctx context.Context,
	load revisionLoad,
	stage FailureStage,
	startedAt time.Time,
	cause error,
) (*enterpriseclient.PreparationReceipt, error) {
	revision := load.revision
	safeErr := errors.New(cause.Error())
	// A revision already serving can fail here, and unloadRevision takes its worker
	// away without going through the registry.
	r.registry.CancelRevisionRuns(revision.DeploymentID, revision.RevisionID)
	r.unloadRevision(revision.RevisionID)
	if !r.registry.MarkLoadFailedIfCurrent(
		revision.DeploymentID,
		revision.RevisionID,
		revision.Generation,
		stage,
		safeErr,
	) {
		return nil, nil
	}
	// A serving reload failure produces no preparation receipt; the residency
	// snapshot is what carries it, so wake the loop instead of waiting out the
	// poll interval.
	if !load.preparing {
		r.controller.Request()
	}
	r.metrics.ObserveRevisionLoad(ctx, time.Since(startedAt), safeErr)
	loadErr := r.runtimeFailure(
		RunFailureServiceNotReady,
		"revision failed to load",
		WorkflowTarget{DeploymentID: revision.DeploymentID, RevisionID: revision.RevisionID},
		stage,
		cause,
	)
	if !load.preparing || !isPrepareFailureStage(stage) {
		return nil, loadErr
	}
	kind, ok := worker.LoadFailureKindOf(cause)
	if !ok {
		kind = appdeploy.PreparationFailureInternal
	}
	return &enterpriseclient.PreparationReceipt{
		Revision:       revision,
		Failure:        &kind,
		FailureMessage: appdeploy.TruncateFailureMessage(safeErr.Error()),
	}, loadErr
}

func isPrepareFailureStage(stage FailureStage) bool {
	switch stage {
	case FailureStageBundleFetch,
		FailureStageDSLMaterialize,
		FailureStageSecretPrepare,
		FailureStageGraphonLoad:
		return true
	default:
		return false
	}
}

// fetchLoadedRevision returns what the worker needs to load the revision, and
// beside it the file policy run admission answers to -- the one part of a
// bundle the runner keeps for itself.
func (r *Runner) fetchLoadedRevision(
	ctx context.Context,
	revision enterpriseclient.AssignedRevisionRef,
) (worker.LoadedRevision, *appdeploy.FilePolicy, error) {
	bundle, err := r.controlPlane.FetchRevisionBundle(ctx, revision)
	if err != nil {
		return worker.LoadedRevision{}, nil, worker.NewLoadFailure(appdeploy.PreparationFailureRuntimeUnavailable, err)
	}
	if !bundle.Kind.Valid() {
		return worker.LoadedRevision{}, nil, worker.NewLoadFailure(
			appdeploy.PreparationFailureRevisionInvalid,
			fmt.Errorf("unsupported runtime bundle kind %q", bundle.Kind),
		)
	}
	dslPath, err := r.dslStore.Write(revision.RevisionID, bundle.DSL)
	if err != nil {
		return worker.LoadedRevision{}, nil, worker.NewLoadFailure(appdeploy.PreparationFailureRuntimeUnavailable, err)
	}
	templates := make([]worker.WorkflowTemplateRef, 0, len(bundle.WorkflowTemplates))
	for _, template := range bundle.WorkflowTemplates {
		path, err := r.dslStore.WriteTemplate(revision.RevisionID, template.ID, template.DSL)
		if err != nil {
			return worker.LoadedRevision{}, nil, worker.NewLoadFailure(appdeploy.PreparationFailureRuntimeUnavailable, err)
		}
		templates = append(templates, worker.WorkflowTemplateRef{
			ID:               template.ID,
			SourceAppID:      template.SourceAppID,
			SourceAppName:    template.SourceAppName,
			SourceWorkflowID: template.SourceWorkflowID,
			SourceVersion:    template.SourceVersion,
			DSLPath:          path,
		})
	}
	loadedRevision := loadedRevisionFromBundle(bundle, dslPath, templates)
	loadedRevision.Generation = revision.Generation
	return loadedRevision, bundle.FilePolicy, nil
}

func loadedRevisionFromBundle(
	bundle enterpriseclient.RevisionBundle,
	dslPath string,
	templates []worker.WorkflowTemplateRef,
) worker.LoadedRevision {
	environment := make([]worker.LoadEnv, 0, len(bundle.Environment))
	for _, value := range bundle.Environment {
		environment = append(environment, worker.LoadEnv{
			TemplateID:             value.TemplateID,
			Key:                    value.Key,
			Value:                  value.Value,
			ValueType:              string(value.ValueType),
			PluginUniqueIdentifier: value.PluginUniqueIdentifier,
		})
	}
	templateSecretEnvNames := make([]worker.TemplateSecretEnvName, 0, len(bundle.TemplateSecretEnvNames))
	for _, name := range bundle.TemplateSecretEnvNames {
		templateSecretEnvNames = append(templateSecretEnvNames, worker.TemplateSecretEnvName{
			TemplateID: name.TemplateID,
			Key:        name.Key,
		})
	}
	credentialSlots := make([]worker.LoadCredentialSlot, 0, len(bundle.CredentialSlots))
	for _, slot := range bundle.CredentialSlots {
		credentialSlots = append(credentialSlots, worker.LoadCredentialSlot{
			ProviderID: slot.ProviderID,
			Category:   slot.Category,
		})
	}
	return worker.LoadedRevision{
		Kind:            bundle.Kind,
		AppID:           bundle.AppID,
		AppName:         bundle.AppName,
		EnvironmentID:   bundle.EnvironmentID,
		SourceVersionID: bundle.SourceVersionID,
		SourceVersion:   bundle.SourceVersion,
		RevisionID:      bundle.RevisionID,
		TenantID:        bundle.TenantID,
		WorkspaceName:   bundle.WorkspaceName,
		DeploymentID:    bundle.DeploymentID,
		DSLPath:         dslPath,
		LoadPlan: worker.LoadPlan{
			CredentialSlots:        credentialSlots,
			EnvVars:                environment,
			SecretEnvNames:         append([]string(nil), bundle.SecretEnvNames...),
			TemplateSecretEnvNames: templateSecretEnvNames,
		},
		WorkflowTemplates:    templates,
		WorkflowToolBindings: bundle.WorkflowToolBindings,
	}
}

func (r *Runner) unloadRevision(revisionID string) {
	r.workers.UnloadRevision(revisionID)
	r.runSecrets.remove(revisionID)
	if err := r.dslStore.Remove(revisionID); err != nil {
		r.logger.Warn("remove revision DSL", "revision_id", revisionID, "err", err)
	}
}
