package biz

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
)

// routeScenario is the shared control-plane fixture the route decision
// projection is read from. Later projections over the same state — the console
// instance state among them — add their own expectation column and run beside
// the rows below rather than inventing a second fixture.
type routeScenario struct {
	name              string
	environmentStatus appdeploy.EnvironmentStatus
	deploymentStatus  appdeploy.DeploymentStatus
	cutoverClosed     bool
	route             apprunnerroute.CachedRoute
	// runner is the observation the console projection reads. Absent means the
	// runner is fresh and has acknowledged what it is serving.
	runner           *runnerObservation
	wantAPIToken     apprunnerroute.APITokenDecision
	wantWebApp       apprunnerroute.WebAppDecision
	wantConsoleState appdeploy.InstanceState
}

func (s routeScenario) projection() routeProjection {
	route := s.route
	return routeProjection{
		Route:             &route,
		EnvironmentStatus: s.environmentStatus,
		DeploymentStatus:  s.deploymentStatus,
		CutoverClosed:     s.cutoverClosed,
	}
}

func (s routeScenario) legacy() legacyRoute {
	legacy := legacyRoute{
		EnvironmentStatus:    s.environmentStatus.String(),
		DeploymentStatus:     s.deploymentStatus.String(),
		TargetKind:           s.route.TargetKind,
		Namespace:            s.route.Namespace,
		ServiceName:          s.route.ServiceName,
		ServicePort:          s.route.ServicePort,
		DirectUpstream:       s.route.DirectUpstream,
		AppID:                s.route.AppID,
		TenantID:             s.route.TenantID,
		EnvironmentID:        s.route.EnvironmentID,
		DeploymentID:         s.route.DeploymentID,
		ServingRevisionID:    s.route.ServingRevisionID,
		AssignmentGeneration: s.route.AssignmentGeneration,
	}
	if s.cutoverClosed {
		legacy.UnavailableReason = legacyUnavailableReasonDeploymentCutover
	}
	return legacy
}

// instance reads the console's projection from the same control-plane facts the
// route decision is read from: the serving slot behind the route's serving
// revision id, and the candidate slot behind the progress status that scenario
// carries.
func (s routeScenario) instance() instanceProjection {
	control := DeploymentControlState{Admission: AdmissionStateOpen, Generation: 1}
	if s.cutoverClosed {
		control.Admission = AdmissionStateClosed
	}
	// A route names a serving revision only once it names the deployment that
	// holds it, and an undeploy candidate without a serving revision is a state
	// the lifecycle rejects outright. Both hold here so the pairing below is
	// read from states a deployment can actually be in.
	if s.route.DeploymentID != "" && s.route.ServingRevisionID != "" {
		control.ServingRevisionID = new(scenarioServingRevisionID)
	}
	action := deploymentActionNone
	switch s.deploymentStatus {
	case appdeploy.DeploymentStatusDeploying:
		action = deploymentActionDeploy
	case appdeploy.DeploymentStatusUndeploying:
		if control.ServingRevisionID != nil {
			action = deploymentActionUndeploy
		}
	}
	if action != deploymentActionNone {
		control.CandidateRevisionID = new(scenarioCandidateRevisionID)
	}
	runner := s.runner
	if runner == nil {
		runner = &runnerObservation{
			LastReconcileAt:           new(scenarioNow.Add(-10 * time.Second)),
			AppliedAssignmentRevision: 3,
		}
	}
	return instanceProjection{
		Control:                   control,
		CandidateAction:           action,
		Runner:                    runner,
		ServingAssignmentRevision: 3,
		ServingFinalizedAt:        new(scenarioNow.Add(-time.Hour)),
		Now:                       scenarioNow,
		Thresholds:                DefaultInstanceStateThresholds(),
	}
}

var (
	scenarioNow                 = time.Date(2026, time.August, 21, 12, 0, 0, 0, time.UTC)
	scenarioServingRevisionID   = uuid.MustParse("33333333-3333-4333-8333-333333333333")
	scenarioCandidateRevisionID = uuid.MustParse("44444444-4444-4444-8444-444444444444")
)

func directTarget() apprunnerroute.CachedRoute {
	return apprunnerroute.CachedRoute{
		TargetKind:     apprunnerroute.TargetKindDirect,
		DirectUpstream: "127.0.0.1:18080",
	}
}

func servingTarget() apprunnerroute.CachedRoute {
	route := directTarget()
	route.AppID = "app"
	route.TenantID = "tenant"
	route.EnvironmentID = "environment"
	route.DeploymentID = "deployment"
	route.ServingRevisionID = "revision"
	route.AssignmentGeneration = 1
	return route
}

func withRoute(route apprunnerroute.CachedRoute, change func(*apprunnerroute.CachedRoute)) apprunnerroute.CachedRoute {
	change(&route)
	return route
}

func routeScenarios() []routeScenario {
	return []routeScenario{
		{
			name:             "no target and no deployment status",
			route:            apprunnerroute.CachedRoute{},
			wantAPIToken:     apprunnerroute.APITokenServiceUnavailable,
			wantWebApp:       apprunnerroute.WebAppEnvironmentUnavailable,
			wantConsoleState: appdeploy.InstanceStateUndeployed,
		},
		{
			name: "missing deployment status on k8s",
			route: apprunnerroute.CachedRoute{
				TargetKind: apprunnerroute.TargetKindK8sService, ServiceName: "runner",
				Namespace: "ns", ServicePort: 5001,
			},
			wantAPIToken:     apprunnerroute.APITokenServiceUnavailable,
			wantWebApp:       apprunnerroute.WebAppEnvironmentUnavailable,
			wantConsoleState: appdeploy.InstanceStateUndeployed,
		},
		{
			name:             "missing deployment status on direct",
			route:            directTarget(),
			wantAPIToken:     apprunnerroute.APITokenServiceUnavailable,
			wantWebApp:       apprunnerroute.WebAppEnvironmentUnavailable,
			wantConsoleState: appdeploy.InstanceStateUndeployed,
		},
		{
			name:             "deployment cutover",
			cutoverClosed:    true,
			route:            servingTarget(),
			wantAPIToken:     apprunnerroute.APITokenDeploymentPending,
			wantWebApp:       apprunnerroute.WebAppNotReady,
			wantConsoleState: appdeploy.InstanceStateRunning,
		},
		{
			name:              "environment deleting",
			environmentStatus: appdeploy.EnvironmentStatusDeleting,
			deploymentStatus:  appdeploy.DeploymentStatusRunning,
			route:             servingTarget(),
			wantAPIToken:      apprunnerroute.APITokenEnvironmentDeleting,
			wantWebApp:        apprunnerroute.WebAppEnvironmentUnavailable,
			wantConsoleState:  appdeploy.InstanceStateRunning,
		},
		{
			name:              "environment pending has no target",
			environmentStatus: appdeploy.EnvironmentStatusPending,
			deploymentStatus:  appdeploy.DeploymentStatusRunning,
			route: withRoute(servingTarget(), func(route *apprunnerroute.CachedRoute) {
				route.TargetKind = ""
				route.DirectUpstream = ""
			}),
			wantAPIToken:     apprunnerroute.APITokenServiceUnavailable,
			wantWebApp:       apprunnerroute.WebAppEnvironmentUnavailable,
			wantConsoleState: appdeploy.InstanceStateRunning,
		},
		{
			name:              "invalid direct upstream",
			environmentStatus: appdeploy.EnvironmentStatusReady,
			deploymentStatus:  appdeploy.DeploymentStatusRunning,
			route: withRoute(servingTarget(), func(route *apprunnerroute.CachedRoute) {
				route.DirectUpstream = "http://127.0.0.1:18080"
			}),
			wantAPIToken:     apprunnerroute.APITokenServiceUnavailable,
			wantWebApp:       apprunnerroute.WebAppEnvironmentUnavailable,
			wantConsoleState: appdeploy.InstanceStateRunning,
		},
		{
			name:             "deployment undeployed",
			deploymentStatus: appdeploy.DeploymentStatusUndeployed,
			route:            directTarget(),
			wantAPIToken:     apprunnerroute.APITokenDeploymentUndeployed,
			wantWebApp:       apprunnerroute.WebAppNotDeployed,
			wantConsoleState: appdeploy.InstanceStateUndeployed,
		},
		{
			name:             "deployment undeployed with a deployment row",
			deploymentStatus: appdeploy.DeploymentStatusUndeployed,
			route: withRoute(servingTarget(), func(route *apprunnerroute.CachedRoute) {
				route.ServingRevisionID = ""
			}),
			wantAPIToken:     apprunnerroute.APITokenDeploymentUndeployed,
			wantWebApp:       apprunnerroute.WebAppUndeployed,
			wantConsoleState: appdeploy.InstanceStateUndeployed,
		},
		{
			name:             "deployment deploying without identity",
			deploymentStatus: appdeploy.DeploymentStatusDeploying,
			route:            directTarget(),
			wantAPIToken:     apprunnerroute.APITokenDeploymentDeploying,
			wantWebApp:       apprunnerroute.WebAppNotDeployed,
			wantConsoleState: appdeploy.InstanceStateStarting,
		},
		{
			name:             "deployment deploying with serving revision",
			deploymentStatus: appdeploy.DeploymentStatusDeploying,
			route:            servingTarget(),
			wantAPIToken:     apprunnerroute.APITokenAvailable,
			wantWebApp:       apprunnerroute.WebAppAllow,
			wantConsoleState: appdeploy.InstanceStateRunning,
		},
		{
			name:             "closed deployment deploying with serving revision",
			deploymentStatus: appdeploy.DeploymentStatusDeploying,
			cutoverClosed:    true,
			route: withRoute(servingTarget(), func(route *apprunnerroute.CachedRoute) {
				route.AssignmentGeneration = 0
			}),
			wantAPIToken:     apprunnerroute.APITokenDeploymentPending,
			wantWebApp:       apprunnerroute.WebAppNotReady,
			wantConsoleState: appdeploy.InstanceStateRunning,
		},
		{
			name:             "deployment undeploying without identity",
			deploymentStatus: appdeploy.DeploymentStatusUndeploying,
			route: withRoute(directTarget(), func(route *apprunnerroute.CachedRoute) {
				route.ServingRevisionID = "revision"
			}),
			wantAPIToken:     apprunnerroute.APITokenDeploymentPending,
			wantWebApp:       apprunnerroute.WebAppNotDeployed,
			wantConsoleState: appdeploy.InstanceStateUndeployed,
		},
		{
			name:             "deployment undeploying with serving revision",
			deploymentStatus: appdeploy.DeploymentStatusUndeploying,
			route:            servingTarget(),
			wantAPIToken:     apprunnerroute.APITokenAvailable,
			wantWebApp:       apprunnerroute.WebAppAllow,
			wantConsoleState: appdeploy.InstanceStateStopping,
		},
		{
			name:             "closed deployment undeploying with serving revision",
			deploymentStatus: appdeploy.DeploymentStatusUndeploying,
			cutoverClosed:    true,
			route:            servingTarget(),
			wantAPIToken:     apprunnerroute.APITokenDeploymentPending,
			wantWebApp:       apprunnerroute.WebAppNotReady,
			wantConsoleState: appdeploy.InstanceStateStopping,
		},
		{
			name:              "deployment running with a silent runner",
			environmentStatus: appdeploy.EnvironmentStatusReady,
			deploymentStatus:  appdeploy.DeploymentStatusRunning,
			route:             servingTarget(),
			runner: &runnerObservation{
				LastReconcileAt:           new(scenarioNow.Add(-10 * time.Minute)),
				AppliedAssignmentRevision: 3,
			},
			wantAPIToken:     apprunnerroute.APITokenAvailable,
			wantWebApp:       apprunnerroute.WebAppAllow,
			wantConsoleState: appdeploy.InstanceStateUnknown,
		},
		{
			name:              "deployment running",
			environmentStatus: appdeploy.EnvironmentStatusReady,
			deploymentStatus:  appdeploy.DeploymentStatusRunning,
			route:             servingTarget(),
			wantAPIToken:      apprunnerroute.APITokenAvailable,
			wantWebApp:        apprunnerroute.WebAppAllow,
			wantConsoleState:  appdeploy.InstanceStateRunning,
		},
		{
			name:             "deployment running without generation",
			deploymentStatus: appdeploy.DeploymentStatusRunning,
			route: withRoute(servingTarget(), func(route *apprunnerroute.CachedRoute) {
				route.AssignmentGeneration = 0
			}),
			wantAPIToken:     apprunnerroute.APITokenDeploymentPending,
			wantWebApp:       apprunnerroute.WebAppNotReady,
			wantConsoleState: appdeploy.InstanceStateRunning,
		},
		{
			name:             "deployment running with incomplete identity",
			deploymentStatus: appdeploy.DeploymentStatusRunning,
			route: withRoute(directTarget(), func(route *apprunnerroute.CachedRoute) {
				route.ServingRevisionID = "revision"
			}),
			wantAPIToken:     apprunnerroute.APITokenDeploymentPending,
			wantWebApp:       apprunnerroute.WebAppNotDeployed,
			wantConsoleState: appdeploy.InstanceStateUndeployed,
		},
		{
			name:             "deployment invalid",
			deploymentStatus: appdeploy.DeploymentStatusInvalid,
			route:            directTarget(),
			wantAPIToken:     apprunnerroute.APITokenDeploymentPending,
			wantWebApp:       apprunnerroute.WebAppNotDeployed,
			wantConsoleState: appdeploy.InstanceStateUndeployed,
		},
		{
			name:             "unhandled deployment status without a serving revision",
			deploymentStatus: appdeploy.DeploymentStatus("future"),
			route: withRoute(directTarget(), func(route *apprunnerroute.CachedRoute) {
				route.DeploymentID = "deployment"
			}),
			wantAPIToken:     apprunnerroute.APITokenDeploymentPending,
			wantWebApp:       apprunnerroute.WebAppNotReady,
			wantConsoleState: appdeploy.InstanceStateUndeployed,
		},
		{
			name: "deployment pending",
			route: withRoute(directTarget(), func(route *apprunnerroute.CachedRoute) {
				route.DeploymentID = "deployment"
			}),
			wantAPIToken:     apprunnerroute.APITokenDeploymentPending,
			wantWebApp:       apprunnerroute.WebAppNotReady,
			wantConsoleState: appdeploy.InstanceStateUndeployed,
		},
		{
			name:             "unknown deployment status",
			deploymentStatus: appdeploy.DeploymentStatus("future"),
			route: withRoute(directTarget(), func(route *apprunnerroute.CachedRoute) {
				route.ServingRevisionID = "revision"
			}),
			wantAPIToken:     apprunnerroute.APITokenServiceUnavailable,
			wantWebApp:       apprunnerroute.WebAppEnvironmentUnavailable,
			wantConsoleState: appdeploy.InstanceStateUndeployed,
		},
	}
}

// The projection decides at fill time what the gateway used to decide at read
// time. Holding it against the frozen read-time judgment on the same fixture is
// what makes that a move rather than a rewrite.
func TestRouteDecisionMatchesTheFrozenReadTimeJudgment(t *testing.T) {
	for _, scenario := range routeScenarios() {
		t.Run(scenario.name, func(t *testing.T) {
			legacy := scenario.legacy()
			require.Equal(t, legacyAvailability(legacy), scenario.projection().decision())
			require.Equal(t, legacyClassifyRouteDecision(legacy), scenario.projection().webAppDecision())
		})
	}
}

func TestRouteDecisionProjection(t *testing.T) {
	for _, scenario := range routeScenarios() {
		t.Run(scenario.name, func(t *testing.T) {
			require.Equal(t, scenario.wantAPIToken, scenario.projection().decision())
			require.Equal(t, scenario.wantWebApp, scenario.projection().webAppDecision())
		})
	}
}

// The route decision and the console instance state are two projections of one
// snapshot, and nothing keeps them in step but this: every pair a caller can
// observe has to be one the product admits. Traffic is never gated on an
// observation (P-A), so an allowed route sits beside every live instance state,
// UNKNOWN and ERROR included; what is never allowed is a route into something
// the control plane says nothing is serving.
func TestRouteDecisionAndConsoleStatePairLegally(t *testing.T) {
	legalStates := map[apprunnerroute.WebAppDecision][]appdeploy.InstanceState{
		apprunnerroute.WebAppAllow: {
			appdeploy.InstanceStateRunning,
			appdeploy.InstanceStateStarting,
			appdeploy.InstanceStateStopping,
			appdeploy.InstanceStateUnknown,
			appdeploy.InstanceStateError,
		},
		apprunnerroute.WebAppNotDeployed: {
			appdeploy.InstanceStateUndeployed,
			appdeploy.InstanceStateStarting,
		},
		apprunnerroute.WebAppNotReady: {
			appdeploy.InstanceStateRunning,
			appdeploy.InstanceStateStarting,
			appdeploy.InstanceStateStopping,
		},
		apprunnerroute.WebAppUndeployed: {
			appdeploy.InstanceStateUndeployed,
			appdeploy.InstanceStateStarting,
			appdeploy.InstanceStateStopping,
		},
	}

	for _, scenario := range routeScenarios() {
		t.Run(scenario.name, func(t *testing.T) {
			state := scenario.instance().state()
			require.Equal(t, scenario.wantConsoleState, state)
			if !scenario.deploymentStatus.Valid() {
				// A status no projection produces has no control state behind
				// it, so there is no pair to hold it to.
				return
			}
			decision := scenario.projection().webAppDecision()
			if decision == apprunnerroute.WebAppEnvironmentUnavailable {
				// An environment that cannot be routed to at all says nothing
				// about what its runner is doing with this deployment.
				return
			}
			require.Contains(t, legalStates[decision], state, "decision %q with instance state %q", decision, state)
		})
	}
}

// Revocation and a disabled developer API never reached the projection: the
// read-time judgment answered them from two fields the fill path now stamps on
// the resolution directly. The frozen judgment is what says those two shortcuts
// still land on the same decision.
func TestRouteDecisionShortcutsMatchTheFrozenReadTimeJudgment(t *testing.T) {
	require.Equal(t, apprunnerroute.APITokenRevoked, legacyAvailability(legacyRoute{Revoked: true}))
	require.Equal(t, apprunnerroute.APITokenDeveloperAPIDisabled, legacyAvailability(legacyRoute{
		UnavailableReason: legacyUnavailableReasonDeveloperAPIDisabled,
	}))
}

const (
	legacyUnavailableReasonDeveloperAPIDisabled = "developer_api_disabled"
	legacyUnavailableReasonDeploymentCutover    = "deployment_cutover"
)

// legacyRoute and the two judgments below are the pre-S3 cached route and the
// read-time functions the gateway ran on it, frozen verbatim as the oracle the
// fill-time projection is held to. No production code reads them.
type legacyRoute struct {
	EnvironmentStatus    string
	DeploymentStatus     string
	UnavailableReason    string
	Revoked              bool
	TargetKind           string
	Namespace            string
	ServiceName          string
	ServicePort          int32
	DirectUpstream       string
	AppID                string
	TenantID             string
	EnvironmentID        string
	DeploymentID         string
	ServingRevisionID    string
	AssignmentGeneration int64
}

func legacyAvailability(r legacyRoute) apprunnerroute.APITokenDecision {
	envStatus := appdeploy.EnvironmentStatus(r.EnvironmentStatus)
	deploymentStatus := appdeploy.DeploymentStatus(r.DeploymentStatus)
	switch {
	case r.Revoked:
		return apprunnerroute.APITokenRevoked
	case r.UnavailableReason == legacyUnavailableReasonDeveloperAPIDisabled:
		return apprunnerroute.APITokenDeveloperAPIDisabled
	case r.UnavailableReason == legacyUnavailableReasonDeploymentCutover:
		return apprunnerroute.APITokenDeploymentPending
	case envStatus == appdeploy.EnvironmentStatusDeleting:
		return apprunnerroute.APITokenEnvironmentDeleting
	case legacyTargetUnavailable(r):
		return apprunnerroute.APITokenServiceUnavailable
	case deploymentStatus == appdeploy.DeploymentStatusUndeployed:
		return apprunnerroute.APITokenDeploymentUndeployed
	case deploymentStatus == appdeploy.DeploymentStatusDeploying && legacyRuntimeIdentityComplete(r):
		return apprunnerroute.APITokenAvailable
	case deploymentStatus == appdeploy.DeploymentStatusDeploying:
		return apprunnerroute.APITokenDeploymentDeploying
	case deploymentStatus == appdeploy.DeploymentStatusUndeploying && legacyRuntimeIdentityComplete(r):
		return apprunnerroute.APITokenAvailable
	case deploymentStatus == appdeploy.DeploymentStatusUndeploying:
		return apprunnerroute.APITokenDeploymentPending
	case deploymentStatus == appdeploy.DeploymentStatusRunning && legacyRuntimeIdentityComplete(r):
		return apprunnerroute.APITokenAvailable
	case deploymentStatus == appdeploy.DeploymentStatusRunning:
		return apprunnerroute.APITokenDeploymentPending
	case deploymentStatus == appdeploy.DeploymentStatusInvalid:
		return apprunnerroute.APITokenDeploymentPending
	case r.DeploymentID != "" && r.ServingRevisionID == "":
		return apprunnerroute.APITokenDeploymentPending
	default:
		return apprunnerroute.APITokenServiceUnavailable
	}
}

func legacyClassifyRouteDecision(r legacyRoute) apprunnerroute.WebAppDecision {
	availability := legacyAvailability(r)
	if availability == apprunnerroute.APITokenEnvironmentDeleting ||
		availability == apprunnerroute.APITokenServiceUnavailable {
		return apprunnerroute.WebAppEnvironmentUnavailable
	}
	if r.DeploymentID == "" {
		return apprunnerroute.WebAppNotDeployed
	}
	switch availability {
	case apprunnerroute.APITokenAvailable:
		return apprunnerroute.WebAppAllow
	case apprunnerroute.APITokenDeploymentUndeployed:
		return apprunnerroute.WebAppUndeployed
	default:
		return apprunnerroute.WebAppNotReady
	}
}

func legacyRuntimeIdentityComplete(r legacyRoute) bool {
	return r.AppID != "" && r.TenantID != "" && r.EnvironmentID != "" &&
		r.DeploymentID != "" && r.ServingRevisionID != "" && r.AssignmentGeneration > 0
}

func legacyTargetUnavailable(r legacyRoute) bool {
	_, err := (apprunnerroute.RouteTarget{
		Kind:           r.TargetKind,
		Namespace:      r.Namespace,
		ServiceName:    r.ServiceName,
		ServicePort:    r.ServicePort,
		DirectUpstream: r.DirectUpstream,
	}).Upstream()
	return err != nil
}
