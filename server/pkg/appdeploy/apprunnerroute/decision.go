package apprunnerroute

import "github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"

type APITokenDecision string

const (
	APITokenAvailable APITokenDecision = "available"
	// APITokenUnknown says the token belongs to no deployment API key at all,
	// which is what lets the gateway hand it to Dify instead of answering for a
	// credential that was never ours.
	APITokenUnknown              APITokenDecision = "unknown_token"
	APITokenRevoked              APITokenDecision = "revoked"
	APITokenDeveloperAPIDisabled APITokenDecision = "developer_api_disabled"
	APITokenEnvironmentDeleting  APITokenDecision = "environment_deleting"
	APITokenServiceUnavailable   APITokenDecision = "service_unavailable"
	APITokenDeploymentUndeployed APITokenDecision = "deployment_undeployed"
	APITokenDeploymentDeploying  APITokenDecision = "deployment_deploying"
	APITokenDeploymentPending    APITokenDecision = "deployment_pending"
)

type WebAppDecision string

const (
	WebAppAllow                  WebAppDecision = "allow"
	WebAppNotFound               WebAppDecision = "web_app_not_found"
	WebAppDisabled               WebAppDecision = "web_app_disabled"
	WebAppPassportInvalid        WebAppDecision = "passport_invalid"
	WebAppAccessDenied           WebAppDecision = "access_denied"
	WebAppNotDeployed            WebAppDecision = "not_deployed"
	WebAppNotReady               WebAppDecision = "not_ready"
	WebAppUndeployed             WebAppDecision = "undeployed"
	WebAppEnvironmentUnavailable WebAppDecision = "environment_unavailable"
)

// APITokenResolution is the whole answer Enterprise fills a route cache entry
// with. The decision is taken where the entry is written, from the same
// snapshot the entry carries, so a reader never recomputes it.
type APITokenResolution struct {
	Decision   APITokenDecision `json:"decision"`
	Route      *CachedRoute     `json:"route,omitempty"`
	RouteEpoch int64            `json:"routeEpoch,omitempty"`
	// CutoverDeny marks a deny a cutover is expected to lift within seconds.
	// The cache reads it to pick the shorter age and no reader ever sees it.
	CutoverDeny bool `json:"-"`
}

type WebAppResolution struct {
	Decision     WebAppDecision               `json:"decision"`
	Route        *CachedRoute                 `json:"route,omitempty"`
	UserID       string                       `json:"userId,omitempty"`
	UserFrom     runtimeidentity.UserFrom     `json:"userFrom,omitempty"`
	UserAuthType runtimeidentity.UserAuthType `json:"userAuthType,omitempty"`
	// The session upload grant is minted alongside the route but is independent
	// of it: uploading never waits on app-runner being reachable, so a decision
	// that denies the route can still carry a grant, and a mint failure leaves
	// it empty rather than failing the lookup.
	FileGrant          string `json:"fileGrant,omitempty"`
	FileGrantExpiresAt int64  `json:"fileGrantExpiresAt,omitempty"`
}
