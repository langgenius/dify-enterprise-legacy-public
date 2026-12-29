// Package runtimeproxy carries a request from an admitted route to the
// app-runner behind it. Access control stays with each router; everything that
// follows the verdict — the upstream, the runtime identity, the task route a
// stop is later replayed from, and its cleanup — is the same on both channels
// and lives here.
package runtimeproxy

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/gateway/appdeploy/taskroute"
)

const UpstreamVar = "dify_upstream"

const taskRouteCleanupTimeout = 100 * time.Millisecond

type Proxy struct {
	signer     *runtimeidentity.Signer
	taskRoutes *taskroute.Store
}

func New(innerSecret string, client redis.UniversalClient) (*Proxy, error) {
	signer, err := runtimeidentity.NewSigner(innerSecret)
	if err != nil {
		return nil, err
	}
	return &Proxy{signer: signer, taskRoutes: taskroute.NewStore(client)}, nil
}

// Request is one admitted call: the route it was admitted on, who is calling,
// and whether it opens a task a later stop has to find its way back to.
type Request struct {
	Route            *apprunnerroute.CachedRoute
	InvokeFrom       runtimeidentity.InvokeFrom
	UserID           string
	UserFrom         runtimeidentity.UserFrom
	UserAuthType     runtimeidentity.UserAuthType
	CredentialDigest string
	StartsTask       bool
}

// Session is what the request carries upstream. It is created by Begin or by
// ResolveStop and is finished by End.
type Session struct {
	target        string
	identityToken string
	taskID        string
}

// Apply stamps the upstream and the runtime identity onto the request. Nothing
// downstream may set either: both are stripped on the way in.
func (s *Session) Apply(r *http.Request) {
	caddyhttp.SetVar(r.Context(), UpstreamVar, s.target)
	r.Header.Set(runtimeidentity.Header, s.identityToken)
}

// Forward carries an admitted request to the app-runner behind its route, and
// releases the task route it opened once the upstream has answered.
func (p *Proxy) Forward(
	w http.ResponseWriter,
	r *http.Request,
	next caddyhttp.Handler,
	req Request,
) error {
	session, denial := p.Begin(r.Context(), req)
	if denial != nil {
		return WriteError(w, *denial)
	}
	session.Apply(r)
	nextErr := next.ServeHTTP(w, r)
	p.End(r.Context(), session)
	return nextErr
}

func (p *Proxy) Begin(ctx context.Context, req Request) (*Session, *Response) {
	if req.Route == nil {
		return nil, routeTargetUnavailable()
	}
	target, err := req.Route.TargetUpstream()
	if err != nil {
		return nil, routeTargetUnavailable()
	}

	scope := runtimeidentity.Scope{
		TenantID:      req.Route.TenantID,
		AppID:         req.Route.AppID,
		EnvironmentID: req.Route.EnvironmentID,
		DeploymentID:  req.Route.DeploymentID,
		RevisionID:    req.Route.ServingRevisionID,
		UserID:        req.UserID,
		UserFrom:      req.UserFrom,
		UserAuthType:  req.UserAuthType,
		InvokeFrom:    req.InvokeFrom,
	}
	var route *taskroute.Route
	if req.StartsTask {
		taskID := uuid.NewString()
		scope.TaskID = taskID
		scope.Generation = req.Route.AssignmentGeneration
		route = &taskroute.Route{
			TaskID:           taskID,
			Target:           taskroute.TargetOf(req.Route),
			TenantID:         req.Route.TenantID,
			AppID:            req.Route.AppID,
			EnvironmentID:    req.Route.EnvironmentID,
			DeploymentID:     req.Route.DeploymentID,
			RevisionID:       req.Route.ServingRevisionID,
			Generation:       req.Route.AssignmentGeneration,
			InvokeFrom:       req.InvokeFrom,
			UserID:           req.UserID,
			UserFrom:         req.UserFrom,
			UserAuthType:     req.UserAuthType,
			CredentialDigest: req.CredentialDigest,
		}
	}
	identityToken, err := p.signer.Issue(scope)
	if err != nil {
		return nil, identityUnavailable()
	}
	session := &Session{target: target, identityToken: identityToken}
	if route == nil {
		return session, nil
	}
	if err := p.taskRoutes.Save(ctx, *route); err != nil {
		return nil, taskRoutingUnavailable()
	}
	session.taskID = route.TaskID
	return session, nil
}

// End drops the task route the session opened. It runs after the upstream has
// answered, on a context of its own: the caller's is usually already cancelled
// by then.
func (p *Proxy) End(ctx context.Context, session *Session) {
	if session.taskID == "" {
		return
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), taskRouteCleanupTimeout)
	defer cancel()
	_ = p.taskRoutes.Delete(cleanupCtx, session.taskID)
}

// ResolveStop answers a stop from the route its run was admitted under, which
// is not necessarily the one serving now. That is deliberate: the stop has to
// reach the revision the run is on.
func (p *Proxy) ResolveStop(
	ctx context.Context,
	taskID string,
	invokeFrom runtimeidentity.InvokeFrom,
	credentialDigest string,
) (*Session, *Response) {
	target, identityToken, err := p.taskRoutes.ResolveStop(ctx, p.signer, taskID, invokeFrom, credentialDigest)
	switch {
	case errors.Is(err, taskroute.ErrNotFound), errors.Is(err, taskroute.ErrCredentialMismatch):
		return nil, invalidTaskCredentials()
	case errors.Is(err, taskroute.ErrIdentityUnavailable):
		return nil, identityUnavailable()
	case err != nil:
		return nil, taskRoutingUnavailable()
	}
	return &Session{target: target, identityToken: identityToken}, nil
}

// StopTaskID reads the task a stop names off the app-runner path, and refuses a
// path whose id the runtime could not have issued.
func StopTaskID(path string) (string, bool) {
	const suffix = "/stop"
	if !strings.HasSuffix(path, suffix) {
		return "", false
	}
	for _, prefix := range []string{"/v1/workflows/tasks/", "/v1/chat-messages/"} {
		if !strings.HasPrefix(path, prefix) {
			continue
		}
		taskID := strings.TrimSuffix(strings.TrimPrefix(path, prefix), suffix)
		return taskID, CanonicalTaskID(taskID)
	}
	return "", false
}

// CanonicalTaskID accepts only the spelling the runtime issues. uuid.Parse also
// admits urn and braced forms, which would key the task route differently from
// the id the run was registered under.
func CanonicalTaskID(taskID string) bool {
	parsed, err := uuid.Parse(taskID)
	return err == nil && parsed.String() == taskID
}
