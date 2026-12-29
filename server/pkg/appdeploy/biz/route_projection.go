package biz

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
)

// routeProjection is the control-plane state one route decision is taken from.
// Every field is read in the same transaction-free snapshot the route itself is
// built from, which is what lets the decision be taken here instead of at the
// gateway: the reader would have nothing newer to consult.
type routeProjection struct {
	Route             *apprunnerroute.CachedRoute
	EnvironmentStatus appdeploy.EnvironmentStatus
	DeploymentStatus  appdeploy.DeploymentStatus
	CutoverClosed     bool
}

func (p routeProjection) decision() apprunnerroute.APITokenDecision {
	switch {
	case p.CutoverClosed:
		return apprunnerroute.APITokenDeploymentPending
	case p.EnvironmentStatus == appdeploy.EnvironmentStatusDeleting:
		return apprunnerroute.APITokenEnvironmentDeleting
	case p.targetUnavailable():
		return apprunnerroute.APITokenServiceUnavailable
	case p.DeploymentStatus == appdeploy.DeploymentStatusUndeployed:
		return apprunnerroute.APITokenDeploymentUndeployed
	case p.DeploymentStatus == appdeploy.DeploymentStatusDeploying && p.runtimeIdentityComplete():
		return apprunnerroute.APITokenAvailable
	case p.DeploymentStatus == appdeploy.DeploymentStatusDeploying:
		return apprunnerroute.APITokenDeploymentDeploying
	case p.DeploymentStatus == appdeploy.DeploymentStatusUndeploying && p.runtimeIdentityComplete():
		return apprunnerroute.APITokenAvailable
	case p.DeploymentStatus == appdeploy.DeploymentStatusUndeploying:
		return apprunnerroute.APITokenDeploymentPending
	case p.DeploymentStatus == appdeploy.DeploymentStatusRunning && p.runtimeIdentityComplete():
		return apprunnerroute.APITokenAvailable
	case p.DeploymentStatus == appdeploy.DeploymentStatusRunning:
		return apprunnerroute.APITokenDeploymentPending
	case p.DeploymentStatus == appdeploy.DeploymentStatusInvalid:
		return apprunnerroute.APITokenDeploymentPending
	case p.deployed() && p.Route.ServingRevisionID == "":
		return apprunnerroute.APITokenDeploymentPending
	default:
		return apprunnerroute.APITokenServiceUnavailable
	}
}

func (p routeProjection) webAppDecision() apprunnerroute.WebAppDecision {
	decision := p.decision()
	if decision == apprunnerroute.APITokenEnvironmentDeleting ||
		decision == apprunnerroute.APITokenServiceUnavailable {
		return apprunnerroute.WebAppEnvironmentUnavailable
	}
	if !p.deployed() {
		return apprunnerroute.WebAppNotDeployed
	}
	switch decision {
	case apprunnerroute.APITokenAvailable:
		return apprunnerroute.WebAppAllow
	case apprunnerroute.APITokenDeploymentUndeployed:
		return apprunnerroute.WebAppUndeployed
	default:
		return apprunnerroute.WebAppNotReady
	}
}

func (p routeProjection) deployed() bool {
	return p.Route != nil && p.Route.DeploymentID != ""
}

// Every field the gateway mints a runtime identity from, generation included:
// what this predicate passes must be signable.
func (p routeProjection) runtimeIdentityComplete() bool {
	return p.Route != nil && p.Route.AppID != "" && p.Route.TenantID != "" &&
		p.Route.EnvironmentID != "" && p.Route.DeploymentID != "" &&
		p.Route.ServingRevisionID != "" && p.Route.AssignmentGeneration > 0
}

func (p routeProjection) targetUnavailable() bool {
	if p.Route == nil {
		return true
	}
	_, err := p.Route.TargetUpstream()
	return err != nil
}

type DeploymentRouteProjector struct {
	environments EnvironmentRepo
	deployments  DeploymentRepo
	revisions    DeploymentRevisionRepo
	runners      RunnerRepo
}

func NewDeploymentRouteProjector(
	environments EnvironmentRepo,
	deployments DeploymentRepo,
	revisions DeploymentRevisionRepo,
	runners RunnerRepo,
) DeploymentRouteProjector {
	return DeploymentRouteProjector{
		environments: environments,
		deployments:  deployments,
		revisions:    revisions,
		runners:      runners,
	}
}

// project omits the route epoch from the projection: it is a property of the
// caller's fence, not of the projected state.
func (p DeploymentRouteProjector) project(ctx context.Context, ref DeploymentRef) (routeProjection, error) {
	env, err := p.environments.Get(ctx, ref.EnvironmentID)
	if err != nil {
		return routeProjection{}, err
	}

	route := &apprunnerroute.CachedRoute{
		EnvironmentID: env.ID.String(),
		Namespace:     env.Namespace,
		AppID:         ref.AppID.String(),
		TenantID:      ref.TenantID.String(),
	}
	projection := routeProjection{
		Route:             route,
		EnvironmentStatus: env.Status,
		DeploymentStatus:  appdeploy.DeploymentStatusUndeployed,
	}
	if env.Status == appdeploy.EnvironmentStatusReady {
		if err := setBackendRouteTarget(ctx, p.runners, env, route); err != nil {
			return routeProjection{}, err
		}
	}

	deployment, err := p.deployments.GetByRef(ctx, ref)
	if err != nil {
		if errors.Is(err, ErrDeploymentNotFound) {
			return projection, nil
		}
		return routeProjection{}, err
	}
	route.DeploymentID = deployment.ID.String()
	projection.CutoverClosed = deployment.Admission == AdmissionStateClosed

	serving, err := loadRevisionProjectionTolerant(ctx, p.revisions, deployment.ServingRevisionID)
	if err != nil {
		return routeProjection{}, err
	}
	candidate, err := loadRevisionProjectionTolerant(ctx, p.revisions, deployment.CandidateRevisionID)
	if err != nil {
		return routeProjection{}, err
	}
	projection.DeploymentStatus = deployment.Status(serving, candidate)

	if deployment.ServingRevisionID != nil {
		route.ServingRevisionID = deployment.ServingRevisionID.String()
		if serving != nil {
			route.AssignmentGeneration = serving.ServingAssignmentGeneration
		}
		if env.Mode == appdeploy.EnvironmentModeIsolated {
			name := apprunnerroute.BuildIsolatedAppRunnerName(env.ID, deployment.ID)
			switch route.TargetKind {
			case apprunnerroute.TargetKindK8sService:
				route.ServiceName = name
			case apprunnerroute.TargetKindDirect:
				route.DirectUpstream = fmt.Sprintf("%s:%d", name, apprunnerroute.APITokenRouteServicePort)
			}
		}
	}

	return projection, nil
}

func setBackendRouteTarget(ctx context.Context, runners RunnerRepo, env *Environment, route *apprunnerroute.CachedRoute) error {
	switch env.Backend {
	case appdeploy.EnvironmentBackendKubernetes:
		route.TargetKind = apprunnerroute.TargetKindK8sService
		route.ServiceName = apprunnerroute.BuildAppRunnerServiceName(env.ID)
		route.ServicePort = apprunnerroute.APITokenRouteServicePort
	case appdeploy.EnvironmentBackendExternal:
		runner, err := runners.GetByOwner(ctx, RunnerOwnerTypeEnvironment, env.ID)
		if errors.Is(err, ErrRunnerNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := apprunnerroute.ValidateDirectUpstream(runner.Endpoint); err != nil {
			return fmt.Errorf("external app-runner endpoint is invalid: %w", err)
		}
		route.TargetKind = apprunnerroute.TargetKindDirect
		route.DirectUpstream = runner.Endpoint
	default:
		return ErrEnvironmentBackendUnavailable
	}
	return nil
}

func loadRevisionProjectionTolerant(ctx context.Context, revisions DeploymentRevisionRepo, id *uuid.UUID) (*RevisionProjection, error) {
	if id == nil {
		return nil, nil
	}
	revision, err := revisions.Get(ctx, *id)
	if err != nil {
		if errors.Is(err, ErrRevisionNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return revision.Projection(), nil
}
