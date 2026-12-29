package apprunnerroute

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
)

func TestAPITokenResolutionRoundTrip(t *testing.T) {
	resolution := APITokenResolution{
		Decision: APITokenAvailable,
		Route: &CachedRoute{
			EnvironmentID:        "env-1",
			TargetKind:           TargetKindK8sService,
			Namespace:            "ns",
			ServiceName:          "apprunner-x",
			ServicePort:          5001,
			AppID:                "app-1",
			TenantID:             "tenant-1",
			DeploymentID:         "deployment-1",
			AssignmentGeneration: 3,
			ServingRevisionID:    "revision-1",
		},
	}
	assert.Equal(t, resolution, APITokenResolutionFromResolveResponse(resolution.ToResolveResponse()))
}

func TestWebAppResolutionRoundTrip(t *testing.T) {
	resolution := WebAppResolution{
		Decision: WebAppAllow,
		UserID:   "end-user-1",
		UserFrom: runtimeidentity.UserFromEndUser,
		Route: &CachedRoute{
			EnvironmentID:        "env-1",
			TargetKind:           TargetKindDirect,
			DirectUpstream:       "127.0.0.1:18080",
			AppID:                "app-1",
			TenantID:             "tenant-1",
			DeploymentID:         "deployment-1",
			AssignmentGeneration: 4,
			ServingRevisionID:    "revision-1",
		},
	}
	assert.Equal(t, resolution, WebAppResolutionFromResolveResponse(resolution.ToResolveResponse()))
}

func TestResolveResponseCarriesEveryDecision(t *testing.T) {
	for _, decision := range []APITokenDecision{
		APITokenAvailable,
		APITokenRevoked,
		APITokenDeveloperAPIDisabled,
		APITokenEnvironmentDeleting,
		APITokenServiceUnavailable,
		APITokenDeploymentUndeployed,
		APITokenDeploymentDeploying,
		APITokenDeploymentPending,
	} {
		resolution := APITokenResolution{Decision: decision}
		assert.Equal(t, decision, APITokenResolutionFromResolveResponse(resolution.ToResolveResponse()).Decision)
	}
	for _, decision := range []WebAppDecision{
		WebAppAllow,
		WebAppNotFound,
		WebAppDisabled,
		WebAppPassportInvalid,
		WebAppAccessDenied,
		WebAppNotDeployed,
		WebAppNotReady,
		WebAppUndeployed,
		WebAppEnvironmentUnavailable,
	} {
		resolution := WebAppResolution{Decision: decision}
		assert.Equal(t, decision, WebAppResolutionFromResolveResponse(resolution.ToResolveResponse()).Decision)
	}
}

// Every proto enum value (except UNSPECIFIED) must map onto a non-empty domain
// string: a new enum value added on the wire without a vocabulary entry here
// would silently degrade gateway routing decisions.
func TestResolveResponseEnumCoverage(t *testing.T) {
	for value, name := range v1.RouteTargetKind_name {
		if value == 0 {
			continue
		}
		require.NotEmpty(t, targetKindFromProto(v1.RouteTargetKind(value)), "unmapped RouteTargetKind %s", name)
	}
}

func TestResolveResponseUnknownValuesFoldToEmpty(t *testing.T) {
	got := APITokenResolutionFromResolveResponse(&v1.ResolveApiTokenRouteResponse{
		TargetKind: v1.RouteTargetKind_ROUTE_TARGET_KIND_UNSPECIFIED,
	})
	assert.Empty(t, got.Decision)
	assert.Empty(t, got.Route.TargetKind)
	assert.Equal(t, APITokenResolution{}, APITokenResolutionFromResolveResponse(nil))
	assert.Equal(t, WebAppResolution{}, WebAppResolutionFromResolveResponse(nil))
}
