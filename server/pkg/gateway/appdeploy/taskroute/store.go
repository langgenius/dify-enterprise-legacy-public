package taskroute

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
)

const keyPrefix = "appdeploy:task-route:"

const taskRouteCrashCleanupRetention = 48 * time.Hour

var (
	ErrNotFound            = errors.New("taskroute: task route not found")
	ErrCredentialMismatch  = errors.New("task credentials do not match the task route")
	ErrIdentityUnavailable = errors.New("runtime identity signing is unavailable")
)

type Route struct {
	TaskID           string                       `json:"task_id"`
	Target           apprunnerroute.RouteTarget   `json:"target"`
	TenantID         string                       `json:"tenant_id"`
	AppID            string                       `json:"app_id"`
	EnvironmentID    string                       `json:"environment_id"`
	DeploymentID     string                       `json:"deployment_id"`
	RevisionID       string                       `json:"revision_id"`
	Generation       int64                        `json:"generation"`
	InvokeFrom       runtimeidentity.InvokeFrom   `json:"invoke_from"`
	UserID           string                       `json:"user_id,omitempty"`
	UserFrom         runtimeidentity.UserFrom     `json:"user_from,omitempty"`
	UserAuthType     runtimeidentity.UserAuthType `json:"user_auth_type,omitempty"`
	CredentialDigest string                       `json:"credential_digest"`
}

func (r Route) IdentityScope() runtimeidentity.Scope {
	return runtimeidentity.Scope{
		TenantID:      r.TenantID,
		AppID:         r.AppID,
		EnvironmentID: r.EnvironmentID,
		DeploymentID:  r.DeploymentID,
		RevisionID:    r.RevisionID,
		TaskID:        r.TaskID,
		Generation:    r.Generation,
		InvokeFrom:    r.InvokeFrom,
		UserID:        r.UserID,
		UserFrom:      r.UserFrom,
		UserAuthType:  r.UserAuthType,
	}
}

type Store struct {
	redis redis.UniversalClient
}

func NewStore(client redis.UniversalClient) *Store {
	return &Store{redis: client}
}

func (s *Store) Save(ctx context.Context, route Route) error {
	if err := validateRoute(route); err != nil {
		return err
	}
	payload, err := json.Marshal(route)
	if err != nil {
		return fmt.Errorf("taskroute: encode task route: %w", err)
	}
	saved, err := s.redis.SetNX(ctx, keyPrefix+route.TaskID, payload, taskRouteCrashCleanupRetention).Result()
	if err != nil {
		return fmt.Errorf("taskroute: save task route: %w", err)
	}
	if !saved {
		return fmt.Errorf("taskroute: task id already exists")
	}
	return nil
}

func (s *Store) Load(ctx context.Context, taskID string) (Route, error) {
	payload, err := s.redis.Get(ctx, keyPrefix+taskID).Bytes()
	if errors.Is(err, redis.Nil) {
		return Route{}, ErrNotFound
	}
	if err != nil {
		return Route{}, fmt.Errorf("taskroute: load task route: %w", err)
	}
	var route Route
	if err := json.Unmarshal(payload, &route); err != nil {
		return Route{}, fmt.Errorf("taskroute: decode task route: %w", err)
	}
	if route.TaskID != taskID {
		return Route{}, fmt.Errorf("taskroute: stored task id does not match key")
	}
	if err := validateRoute(route); err != nil {
		return Route{}, err
	}
	return route, nil
}

func (s *Store) Delete(ctx context.Context, taskID string) error {
	if err := s.redis.Del(ctx, keyPrefix+taskID).Err(); err != nil {
		return fmt.Errorf("taskroute: delete task route: %w", err)
	}
	return nil
}

// identitySigner is what a stop needs from the gateway's runtime identity signer.
type identitySigner interface {
	Issue(runtimeidentity.Scope) (string, error)
}

// ResolveStop authorizes a stop against the route its run was admitted under and
// answers where to send it and under what identity. A stop reaches the revision
// the run is on, which is not necessarily the one serving now, so the stored
// route is the only routing input.
func (s *Store) ResolveStop(
	ctx context.Context,
	signer identitySigner,
	taskID string,
	invokeFrom runtimeidentity.InvokeFrom,
	credentialDigest string,
) (target string, identityToken string, err error) {
	route, err := s.Load(ctx, taskID)
	if err != nil {
		return "", "", err
	}
	if route.InvokeFrom != invokeFrom || route.CredentialDigest != credentialDigest {
		return "", "", ErrCredentialMismatch
	}
	target, err = route.Target.Upstream()
	if err != nil {
		return "", "", fmt.Errorf("taskroute: resolve stop target: %w", err)
	}
	identityToken, err = signer.Issue(route.IdentityScope())
	if err != nil {
		return "", "", fmt.Errorf("%w: %w", ErrIdentityUnavailable, err)
	}
	return target, identityToken, nil
}

// TargetOf projects the routing coordinates a stop later replays from.
func TargetOf(route *apprunnerroute.CachedRoute) apprunnerroute.RouteTarget {
	return apprunnerroute.RouteTarget{
		Kind:           route.TargetKind,
		Namespace:      route.Namespace,
		ServiceName:    route.ServiceName,
		ServicePort:    route.ServicePort,
		DirectUpstream: route.DirectUpstream,
	}
}

func validateRoute(route Route) error {
	taskID, err := uuid.Parse(route.TaskID)
	if err != nil || taskID.String() != route.TaskID {
		return fmt.Errorf("taskroute: task id is invalid")
	}
	for _, value := range []string{
		route.TenantID,
		route.AppID,
		route.EnvironmentID,
		route.DeploymentID,
		route.RevisionID,
		route.CredentialDigest,
	} {
		if value == "" || value != strings.TrimSpace(value) {
			return fmt.Errorf("taskroute: task route is invalid")
		}
	}
	if route.Generation <= 0 {
		return fmt.Errorf("taskroute: task route is invalid")
	}
	if _, err := route.Target.Upstream(); err != nil {
		return fmt.Errorf("taskroute: task route is invalid: %w", err)
	}
	switch route.InvokeFrom {
	case runtimeidentity.InvokeFromServiceAPI:
		if route.UserID != "" || route.UserFrom != "" || route.UserAuthType != "" {
			return fmt.Errorf("taskroute: task route is invalid")
		}
	case runtimeidentity.InvokeFromWebApp:
		if route.UserID == "" || route.UserID != strings.TrimSpace(route.UserID) ||
			route.UserFrom != runtimeidentity.UserFromEndUser || !route.UserAuthType.Valid() {
			return fmt.Errorf("taskroute: task route is invalid")
		}
	default:
		return fmt.Errorf("taskroute: task route is invalid")
	}
	return nil
}
