// Package runtimeidentity defines the per-request identity assertion that the
// AppDeploy gateways issue for AppRunner. A run or stop assertion also carries
// the task and deployment generation used to fence admission and cancellation.
package runtimeidentity

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/util/jws"
)

const Header = "X-Dify-Runtime-Identity"

const (
	maxIdentitySize         = 4096
	DefaultFutureSkew       = 30 * time.Second
	RequestIdentityLifetime = time.Minute
)

var (
	ErrNotConfigured = errors.New("runtimeidentity: signing secret is not configured")
	ErrInvalid       = errors.New("runtimeidentity: identity is invalid")
)

type InvokeFrom string

const (
	InvokeFromServiceAPI InvokeFrom = "service-api"
	InvokeFromWebApp     InvokeFrom = "web-app"
	InvokeFromDebugger   InvokeFrom = "debugger"
)

func (i InvokeFrom) Valid() bool {
	return i == InvokeFromServiceAPI || i == InvokeFromWebApp || i == InvokeFromDebugger
}

type UserFrom string

const (
	UserFromAccount UserFrom = "account"
	UserFromEndUser UserFrom = "end-user"
)

func (u UserFrom) Valid() bool {
	return u == UserFromAccount || u == UserFromEndUser
}

type UserAuthType string

const (
	UserAuthTypePublic   UserAuthType = "public"
	UserAuthTypeInternal UserAuthType = "internal"
	UserAuthTypeExternal UserAuthType = "external"
)

func (a UserAuthType) Valid() bool {
	return a == UserAuthTypePublic || a == UserAuthTypeInternal || a == UserAuthTypeExternal
}

type Scope struct {
	TenantID      string
	AppID         string
	EnvironmentID string
	DeploymentID  string
	RevisionID    string
	TaskID        string
	Generation    int64
	InvokeFrom    InvokeFrom
	UserID        string
	UserFrom      UserFrom
	UserAuthType  UserAuthType
}

type Identity struct {
	TenantID      string       `json:"tenant_id"`
	AppID         string       `json:"app_id"`
	EnvironmentID string       `json:"environment_id"`
	DeploymentID  string       `json:"deployment_id"`
	RevisionID    string       `json:"revision_id"`
	TaskID        string       `json:"task_id,omitempty"`
	Generation    int64        `json:"generation,omitempty"`
	InvokeFrom    InvokeFrom   `json:"invoke_from"`
	UserID        string       `json:"user_id,omitempty"`
	UserFrom      UserFrom     `json:"user_from,omitempty"`
	UserAuthType  UserAuthType `json:"user_auth_type,omitempty"`
	IssuedAt      int64        `json:"issued_at"`
	ExpiresAt     int64        `json:"expires_at"`
}

func (i Identity) Scope() Scope {
	return Scope{
		TenantID:      i.TenantID,
		AppID:         i.AppID,
		EnvironmentID: i.EnvironmentID,
		DeploymentID:  i.DeploymentID,
		RevisionID:    i.RevisionID,
		TaskID:        i.TaskID,
		Generation:    i.Generation,
		InvokeFrom:    i.InvokeFrom,
		UserID:        i.UserID,
		UserFrom:      i.UserFrom,
		UserAuthType:  i.UserAuthType,
	}
}

type Signer struct {
	keys *jws.KeySet
	now  func() time.Time
}

func NewSigner(secret string) (*Signer, error) {
	keys, err := jws.NewKeySetFromSharedSecret(strings.TrimSpace(secret))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotConfigured, err)
	}
	return &Signer{keys: keys, now: func() time.Time { return time.Now().UTC() }}, nil
}

func (s *Signer) Issue(scope Scope) (string, error) {
	if err := validateScope(scope); err != nil {
		return "", err
	}
	now := s.now().UTC().Truncate(time.Second)
	expiresAt := now.Add(RequestIdentityLifetime)
	identity := Identity{
		TenantID:      scope.TenantID,
		AppID:         scope.AppID,
		EnvironmentID: scope.EnvironmentID,
		DeploymentID:  scope.DeploymentID,
		RevisionID:    scope.RevisionID,
		TaskID:        scope.TaskID,
		Generation:    scope.Generation,
		InvokeFrom:    scope.InvokeFrom,
		UserID:        scope.UserID,
		UserFrom:      scope.UserFrom,
		UserAuthType:  scope.UserAuthType,
		IssuedAt:      now.Unix(),
		ExpiresAt:     expiresAt.Unix(),
	}
	token, err := jws.Sign(s.keys, jws.NewClaimsAt(jws.AudAppRunnerRuntimeIdentity, now, expiresAt, identity))
	if err != nil {
		return "", fmt.Errorf("issue runtime identity: %w", err)
	}
	if len(token) > maxIdentitySize {
		return "", fmt.Errorf("%w: token exceeds %d bytes", ErrInvalid, maxIdentitySize)
	}
	return token, nil
}

type Verifier struct {
	keys *jws.KeySet
	now  func() time.Time
}

func NewVerifier(secret string) (*Verifier, error) {
	keys, err := jws.NewKeySetFromSharedSecret(strings.TrimSpace(secret))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotConfigured, err)
	}
	return &Verifier{keys: keys, now: func() time.Time { return time.Now().UTC() }}, nil
}

func (v *Verifier) Verify(token string) (Identity, error) {
	if strings.TrimSpace(token) == "" || len(token) > maxIdentitySize {
		return Identity{}, ErrInvalid
	}
	now := v.now().UTC()
	var identity Identity
	if err := jws.VerifyAt(v.keys, token, jws.AudAppRunnerRuntimeIdentity, now, &identity); err != nil {
		return Identity{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if identity.IssuedAt <= 0 ||
		identity.ExpiresAt <= identity.IssuedAt ||
		identity.ExpiresAt > identity.IssuedAt+int64(RequestIdentityLifetime/time.Second) ||
		identity.IssuedAt > now.Add(DefaultFutureSkew).Unix() {
		return Identity{}, ErrInvalid
	}
	if err := validateScope(identity.Scope()); err != nil {
		return Identity{}, err
	}
	return identity, nil
}

func validateScope(scope Scope) error {
	for _, value := range []string{
		scope.TenantID,
		scope.AppID,
		scope.EnvironmentID,
		scope.DeploymentID,
		scope.RevisionID,
	} {
		if value == "" || value != strings.TrimSpace(value) {
			return ErrInvalid
		}
	}
	if scope.TaskID == "" {
		if scope.Generation != 0 {
			return ErrInvalid
		}
	} else {
		taskID, err := uuid.Parse(scope.TaskID)
		if err != nil || taskID.String() != scope.TaskID || scope.Generation <= 0 {
			return ErrInvalid
		}
	}
	switch scope.InvokeFrom {
	case InvokeFromServiceAPI:
		if scope.UserID != "" || scope.UserFrom != "" || scope.UserAuthType != "" {
			return ErrInvalid
		}
	case InvokeFromWebApp:
		if scope.UserID == "" || scope.UserID != strings.TrimSpace(scope.UserID) ||
			scope.UserFrom != UserFromEndUser || !scope.UserAuthType.Valid() {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}
