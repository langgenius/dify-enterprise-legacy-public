package k8s

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/google/uuid"
	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

const appRunnerPort = int32(5001)

type BackendProvisioner struct {
	newClient  ProbeClientFactory
	runtime    AppRunnerRuntimeConfig
	isolated   biz.DeploymentRepo
	joinTokens RunnerJoinTokens
	placement  biz.EnvironmentPlacement
}

type RunnerJoinTokens interface {
	VerifyJoinToken(ctx context.Context, runnerID uuid.UUID, token string) error
	GenerateJoinToken(runnerID uuid.UUID) (biz.RunnerJoinToken, error)
	StoreJoinTokenDigest(ctx context.Context, runnerID uuid.UUID, digest string) error
}

type BackendProvisionerParams struct {
	NewClient  ProbeClientFactory
	Runtime    AppRunnerRuntimeConfig
	Isolated   biz.DeploymentRepo
	JoinTokens RunnerJoinTokens
	Placement  biz.EnvironmentPlacement
}

func NewBackendProvisioner(params BackendProvisionerParams) *BackendProvisioner {
	return &BackendProvisioner{
		newClient:  params.NewClient,
		runtime:    params.Runtime,
		isolated:   params.Isolated,
		joinTokens: params.JoinTokens,
		placement:  params.Placement,
	}
}

func (p *BackendProvisioner) Backend() appdeploy.EnvironmentBackend {
	return appdeploy.EnvironmentBackendKubernetes
}

func (p *BackendProvisioner) TeardownEnvironment(ctx context.Context, spec biz.EnvironmentSpec) error {
	client, err := p.newClient(spec)
	if err != nil {
		return err
	}
	names, err := client.ListAppRunnerNames(ctx, AppRunnerListSpec{
		Namespace:     spec.Namespace,
		EnvironmentID: spec.EnvironmentID,
	})
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := client.DeleteAppRunner(ctx, AppRunnerDeleteSpec{
			Name:          name,
			Namespace:     spec.Namespace,
			EnvironmentID: spec.EnvironmentID,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (p *BackendProvisioner) TestConnection(ctx context.Context, spec biz.EnvironmentSpec) (biz.ConnectionResult, error) {
	client, err := p.newClient(spec)
	if err != nil {
		return biz.ConnectionResult{OK: false, Message: fmt.Sprintf("invalid cluster config: %v", err)}, nil
	}
	_, err = client.ListAppRunnerNames(ctx, AppRunnerListSpec{
		Namespace:     spec.Namespace,
		EnvironmentID: spec.EnvironmentID,
	})
	if err != nil {
		return biz.ConnectionResult{OK: false, Message: fmt.Sprintf("namespace unreachable or unauthorized: %v", err)}, nil
	}
	return biz.ConnectionResult{
		OK:      true,
		Message: "namespace reachable",
	}, nil
}

func (p *BackendProvisioner) CheckEnvironmentAccess(ctx context.Context, spec biz.EnvironmentSpec) error {
	client, err := p.newClient(spec)
	if err != nil {
		return &biz.BootstrapError{Code: biz.BootstrapErrInvalidK8sConfig, Message: err.Error()}
	}

	if p.placement.ArbitraryNamespaceEnabled {
		exists, err := client.NamespaceExists(ctx, spec.Namespace)
		if err != nil {
			return &biz.BootstrapError{Code: classifyK8sError(err), Message: err.Error()}
		}
		if !exists {
			return &biz.BootstrapError{
				Code:    biz.BootstrapErrNamespaceMissing,
				Message: "namespace " + spec.Namespace + " not found",
			}
		}
	}
	_, err = client.ListAppRunnerNames(ctx, AppRunnerListSpec{
		Namespace:     spec.Namespace,
		EnvironmentID: spec.EnvironmentID,
	})
	if err != nil {
		return &biz.BootstrapError{Code: classifyK8sError(err), Message: err.Error()}
	}
	return nil
}

func (p *BackendProvisioner) ReconcileEnvironment(ctx context.Context, spec biz.EnvironmentSpec) error {
	client, err := p.newClient(spec)
	if err != nil {
		return &biz.BootstrapError{Code: biz.BootstrapErrInvalidK8sConfig, Message: err.Error()}
	}
	if spec.Mode == appdeploy.EnvironmentModeIsolated {
		return nil
	}
	return p.stepAppRunner(ctx, client, spec)
}

func (p *BackendProvisioner) ReconcileRunners(ctx context.Context, spec biz.EnvironmentSpec) error {
	client, err := p.newClient(spec)
	if err != nil {
		return &biz.BootstrapError{Code: biz.BootstrapErrInvalidK8sConfig, Message: err.Error()}
	}
	return p.reconcileRunners(ctx, client, spec)
}

func (p *BackendProvisioner) reconcileRunners(ctx context.Context, client ProbeClient, spec biz.EnvironmentSpec) error {
	if p.isolated == nil {
		return &biz.BootstrapError{Code: biz.BootstrapErrInvalidK8sConfig, Message: "isolated deployment reader not configured"}
	}
	targets, err := p.isolated.ActiveIsolatedTargets(ctx, spec.EnvironmentID)
	if err != nil {
		return err
	}

	expected := make(map[string]struct{}, len(targets))
	for _, target := range targets {
		expected[apprunnerroute.BuildIsolatedAppRunnerName(spec.EnvironmentID, target.DeploymentID)] = struct{}{}
	}

	existing, err := client.ListAppRunnerNames(ctx, AppRunnerListSpec{
		Namespace:     spec.Namespace,
		EnvironmentID: spec.EnvironmentID,
	})
	if err != nil {
		return &biz.BootstrapError{Code: classifyK8sError(err), Message: err.Error()}
	}
	var failures []error
	for _, name := range existing {
		if _, keep := expected[name]; keep {
			continue
		}
		if err := client.DeleteAppRunner(ctx, AppRunnerDeleteSpec{
			Name:          name,
			Namespace:     spec.Namespace,
			EnvironmentID: spec.EnvironmentID,
		}); err != nil {
			failures = append(failures, &biz.BootstrapError{Code: classifyK8sError(err), Message: err.Error()})
		}
	}

	// Applying is the whole job: whether a preparing runner actually comes up is
	// reported by the runner itself, as a preparation result against its
	// revision, and the recovery scan fails revisions that never report.
	for _, target := range targets {
		if err := validateIsolatedTarget(target); err != nil {
			failures = append(failures, newIsolatedProvisionError(target.DeploymentID, biz.IsolatedProvisionFailureTargetInvalid, err))
			continue
		}
		applySpec, err := p.buildIsolatedApplySpec(ctx, client, spec, target)
		if err != nil {
			failures = append(failures, newIsolatedProvisionError(target.DeploymentID, isolatedBuildFailureKind(err), err))
			continue
		}
		if err := client.ApplyAppRunner(ctx, applySpec); err != nil {
			failures = append(failures, newIsolatedProvisionError(target.DeploymentID, isolatedApplyFailureKind(err), err))
		}
	}
	return errors.Join(failures...)
}

func isolatedBuildFailureKind(err error) biz.IsolatedProvisionFailureKind {
	if errors.Is(err, biz.ErrInvalidRunnerJoinToken) {
		return biz.IsolatedProvisionFailureTargetInvalid
	}
	return isolatedApplyFailureKind(err)
}

func newIsolatedProvisionError(
	deploymentID uuid.UUID,
	kind biz.IsolatedProvisionFailureKind,
	cause error,
) *biz.IsolatedProvisionError {
	return &biz.IsolatedProvisionError{DeploymentID: deploymentID, Kind: kind, Cause: cause}
}

func validateIsolatedTarget(target biz.IsolatedDeploymentTarget) error {
	switch {
	case target.RunnerID == uuid.Nil:
		return errors.New("isolated runner id is required")
	case target.TenantID == uuid.Nil:
		return errors.New("isolated tenant id is required")
	case target.DeploymentID == uuid.Nil:
		return errors.New("isolated deployment id is required")
	case target.AppID == uuid.Nil:
		return errors.New("isolated app id is required")
	case !target.IsolatedCPU.Valid():
		return fmt.Errorf("isolated cpu must be at least %d millicores", appdeploy.MinMilliCPU)
	default:
		return nil
	}
}

func isolatedApplyFailureKind(err error) biz.IsolatedProvisionFailureKind {
	switch {
	case errors.Is(err, biz.ErrK8sUnauthorized), errors.Is(err, biz.ErrK8sForbidden):
		return biz.IsolatedProvisionFailureTargetAccessDenied
	case apierrors.IsTimeout(err), apierrors.IsServerTimeout(err), apierrors.IsTooManyRequests(err), apierrors.IsServiceUnavailable(err), errors.Is(err, context.DeadlineExceeded):
		return biz.IsolatedProvisionFailureTargetUnavailable
	default:
		return biz.IsolatedProvisionFailureInternal
	}
}

func (p *BackendProvisioner) buildIsolatedApplySpec(
	ctx context.Context,
	client ProbeClient,
	spec biz.EnvironmentSpec,
	target biz.IsolatedDeploymentTarget,
) (AppRunnerApplySpec, error) {
	name := apprunnerroute.BuildIsolatedAppRunnerName(spec.EnvironmentID, target.DeploymentID)
	return p.buildApplySpec(ctx, client, spec, &target, target.RunnerID, name)
}

func isolatedLabels(base map[string]string, target biz.IsolatedDeploymentTarget, runnerID string) map[string]string {
	labels := maps.Clone(base)
	labels[appRunnerLabelRunnerID] = runnerID
	labels[appRunnerLabelOwnerType] = appRunnerOwnerTypeDeployment
	labels[appRunnerLabelOwnerID] = target.DeploymentID.String()
	labels[appRunnerLabelDeploymentID] = target.DeploymentID.String()
	labels[appRunnerLabelAppID] = target.AppID.String()
	return labels
}

func (p *BackendProvisioner) stepAppRunner(ctx context.Context, client ProbeClient, spec biz.EnvironmentSpec) error {
	applySpec, err := p.buildAppRunnerApplySpec(ctx, client, spec)
	if err != nil {
		if errors.Is(err, biz.ErrRunnerControlNotConfigured) {
			return &biz.BootstrapError{Code: biz.BootstrapErrInvalidK8sConfig, Message: err.Error()}
		}
		if errors.Is(err, ErrInvalidAppRunnerControlEndpoint) {
			return &biz.BootstrapError{Code: biz.BootstrapErrControlEndpointInvalid, Message: err.Error()}
		}
		if errors.Is(err, ErrInvalidCodeExecutionConfig) {
			return &biz.BootstrapError{Code: biz.BootstrapErrInvalidK8sConfig, Message: err.Error()}
		}
		if errors.Is(err, ErrInvalidAppRunnerLaunchSpec) {
			return &biz.BootstrapError{Code: biz.BootstrapErrInvalidK8sConfig, Message: err.Error()}
		}
		return err
	}
	if err := client.ApplyAppRunner(ctx, applySpec); err != nil {
		return &biz.BootstrapError{Code: classifyApplyError(err), Message: err.Error()}
	}
	return nil
}

func (p *BackendProvisioner) buildAppRunnerApplySpec(
	ctx context.Context,
	client ProbeClient,
	spec biz.EnvironmentSpec,
) (AppRunnerApplySpec, error) {
	name := apprunnerroute.BuildAppRunnerServiceName(spec.EnvironmentID)
	return p.buildApplySpec(ctx, client, spec, nil, spec.RunnerID, name)
}

func (p *BackendProvisioner) buildApplySpec(
	ctx context.Context,
	client ProbeClient,
	spec biz.EnvironmentSpec,
	target *biz.IsolatedDeploymentTarget,
	runnerID uuid.UUID,
	name string,
) (AppRunnerApplySpec, error) {
	joinToken, err := client.GetAppRunnerJoinToken(ctx, spec.Namespace, name)
	if err != nil {
		return AppRunnerApplySpec{}, err
	}
	if joinToken != "" && p.joinTokens != nil {
		verifyErr := p.joinTokens.VerifyJoinToken(ctx, runnerID, joinToken)
		if verifyErr == nil {
			launch, err := p.runtime.BuildLaunchSpec(spec, target, joinToken)
			if err != nil {
				return AppRunnerApplySpec{}, err
			}
			return p.applySpec(spec, launch, target)
		}
		if !errors.Is(verifyErr, biz.ErrInvalidRunnerJoinToken) {
			return AppRunnerApplySpec{}, verifyErr
		}
	}
	if p.joinTokens == nil {
		return AppRunnerApplySpec{}, biz.ErrRunnerControlNotConfigured
	}
	issued, err := p.joinTokens.GenerateJoinToken(runnerID)
	if err != nil {
		return AppRunnerApplySpec{}, err
	}
	launch, err := p.runtime.BuildLaunchSpec(spec, target, issued.Token)
	if err != nil {
		return AppRunnerApplySpec{}, err
	}
	applySpec, err := p.applySpec(spec, launch, target)
	if err != nil {
		return AppRunnerApplySpec{}, err
	}
	if err := client.SetAppRunnerJoinToken(ctx, AppRunnerJoinTokenSpec{
		Name:        applySpec.Name,
		Namespace:   applySpec.Namespace,
		Labels:      applySpec.Labels,
		Annotations: applySpec.Annotations,
		JoinToken:   issued.Token,
	}); err != nil {
		return AppRunnerApplySpec{}, err
	}
	if err := p.joinTokens.StoreJoinTokenDigest(ctx, runnerID, issued.Digest); err != nil {
		return AppRunnerApplySpec{}, err
	}
	return applySpec, nil
}

func (p *BackendProvisioner) applySpec(spec biz.EnvironmentSpec, launch AppRunnerLaunchSpec, target *biz.IsolatedDeploymentTarget) (AppRunnerApplySpec, error) {
	labels, annotations, err := appRunnerMetadata(spec)
	if err != nil {
		return AppRunnerApplySpec{}, err
	}
	if target != nil {
		labels = isolatedLabels(labels, *target, launch.RunnerID)
	} else {
		labels[appRunnerLabelRunnerID] = launch.RunnerID
		labels[appRunnerLabelOwnerType] = appRunnerOwnerTypeEnvironment
		labels[appRunnerLabelOwnerID] = spec.EnvironmentID.String()
	}
	return AppRunnerApplySpec{
		Name:                   launch.Name,
		RunnerID:               launch.RunnerID,
		Namespace:              spec.Namespace,
		Labels:                 labels,
		Annotations:            annotations,
		Image:                  launch.Image,
		ConfigYAML:             launch.ConfigYAML,
		Port:                   appRunnerPort,
		JoinToken:              launch.JoinToken,
		InnerSecret:            launch.InnerSecret,
		PluginDaemonEndpoint:   launch.PluginDaemonEndpoint,
		PluginDaemonKey:        launch.PluginDaemonKey,
		CPU:                    launch.CPU,
		MaxMemoryMiB:           launch.MaxMemoryMiB,
		ImagePullSecrets:       p.runtime.ImagePullSecrets,
		WorkerPoolSizeOverride: launch.WorkerPoolSizeOverride,
		CodeExecution:          launch.CodeExecution,
		Observability:          launch.Observability,
		MultimodalSendFormat:   launch.MultimodalSendFormat,
		Mode:                   spec.Mode,
	}, nil
}

const (
	appRunnerLabelApp             = "app"
	appRunnerLabelAppValue        = "dify-app-runner"
	appRunnerLabelEnvironmentID   = "appdeploy.dify.ai/environment-id"
	appRunnerLabelEnvironmentMode = "appdeploy.dify.ai/environment-mode"
	appRunnerLabelRunnerID        = "appdeploy.dify.ai/runner-id"
	appRunnerLabelOwnerType       = "appdeploy.dify.ai/owner-type"
	appRunnerLabelOwnerID         = "appdeploy.dify.ai/owner-id"
	appRunnerLabelDeploymentID    = "appdeploy.dify.ai/deployment-id"
	appRunnerLabelAppID           = "appdeploy.dify.ai/app-id"

	appRunnerAnnotationEnvironmentName = "appdeploy.dify.ai/environment-name"
)

const (
	appRunnerOwnerTypeEnvironment = "environment"
	appRunnerOwnerTypeDeployment  = "deployment"
)

func appRunnerMetadata(spec biz.EnvironmentSpec) (map[string]string, map[string]string, error) {
	labels := map[string]string{
		appRunnerLabelApp:             appRunnerLabelAppValue,
		appRunnerLabelEnvironmentID:   spec.EnvironmentID.String(),
		appRunnerLabelEnvironmentMode: string(spec.Mode),
	}
	annotations := map[string]string{appRunnerAnnotationEnvironmentName: strings.TrimSpace(spec.Name)}
	return labels, annotations, nil
}

func classifyK8sError(err error) biz.BootstrapErrorCode {
	if errors.Is(err, biz.ErrK8sUnauthorized) {
		return biz.BootstrapErrAuthRejected
	}
	if errors.Is(err, biz.ErrK8sForbidden) {
		return biz.BootstrapErrInsufficientRBAC
	}
	return biz.BootstrapErrK8sUnreachable
}

func classifyApplyError(err error) biz.BootstrapErrorCode {
	if errors.Is(err, biz.ErrK8sUnauthorized) {
		return biz.BootstrapErrAuthRejected
	}
	if errors.Is(err, biz.ErrK8sForbidden) {
		return biz.BootstrapErrInsufficientRBAC
	}
	if apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) {
		return biz.BootstrapErrInvalidK8sConfig
	}
	return biz.BootstrapErrApplyFailed
}
