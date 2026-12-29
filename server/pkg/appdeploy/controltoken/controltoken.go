package controltoken

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/util/jws"
)

const (
	issuer                = "dify-enterprise"
	tokenTTL              = 5 * time.Minute
	maxControlTokenLength = 4096
)

type Claims struct {
	Issuer        string `json:"iss"`
	Subject       string `json:"sub"`
	TenantID      string `json:"tenant_id,omitempty"`
	EnvironmentID string `json:"environment_id"`
	RunnerID      string `json:"runner_id"`
	DeploymentID  string `json:"deployment_id,omitempty"`
}

type SigningKey string

type KeySet struct {
	keys []string
}

func NewKeySet(primary SigningKey, previous ...SigningKey) KeySet {
	var ks KeySet
	for _, k := range append([]SigningKey{primary}, previous...) {
		if k != "" {
			ks.keys = append(ks.keys, string(k))
		}
	}
	return ks
}

func (k KeySet) signKey() string {
	if len(k.keys) == 0 {
		return ""
	}
	return k.keys[0]
}

func (k KeySet) verifyKeys() []string { return k.keys }

type Signer struct {
	keys KeySet
}

func NewSigner(keys KeySet) *Signer { return &Signer{keys: keys} }

func (s *Signer) IssueControlToken(scope RunnerScope) (string, time.Time, error) {
	key := s.keys.signKey()
	if key == "" {
		return "", time.Time{}, ErrControlTokenNotConfigured
	}
	if err := scope.Validate(); err != nil {
		return "", time.Time{}, err
	}
	keySet, err := jws.NewKeySetFromSharedSecret(key)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("%w: %w", ErrControlTokenNotConfigured, err)
	}
	claims := Claims{
		Issuer:        issuer,
		Subject:       "apprunner:" + scope.RunnerID.String(),
		TenantID:      formatScopeID(scope.TenantID),
		EnvironmentID: formatScopeID(scope.EnvironmentID),
		RunnerID:      scope.RunnerID.String(),
		DeploymentID:  formatScopeID(scope.DeploymentID),
	}
	expiresAt := time.Now().UTC().Add(tokenTTL).Truncate(time.Second)
	signed, err := jws.Sign(keySet, jws.NewClaims(jws.AudAppRunnerControlToken, tokenTTL, claims))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("%w: %w", ErrGenerateTokenFailed, err)
	}
	return signed, expiresAt, nil
}

type Verifier struct {
	keys KeySet
}

func NewVerifier(keys KeySet) *Verifier { return &Verifier{keys: keys} }

func (v *Verifier) Verify(token string) (*RunnerScope, error) {
	if len(token) > maxControlTokenLength {
		return nil, ErrInvalidControlToken
	}
	if strings.TrimSpace(token) == "" {
		return nil, ErrMissingBearerToken
	}
	verifyKeys := v.keys.verifyKeys()
	if len(verifyKeys) == 0 {
		return nil, ErrControlTokenNotConfigured
	}
	var claims Claims
	verified := false
	for _, key := range verifyKeys {
		keySet, err := jws.NewKeySetFromSharedSecret(key)
		if err != nil {
			continue
		}
		var candidate Claims
		if err := jws.Verify(keySet, token, jws.AudAppRunnerControlToken, &candidate); err == nil {
			claims = candidate
			verified = true
			break
		}
	}
	if !verified || claims.Issuer != issuer {
		return nil, ErrInvalidControlToken
	}
	if claims.Subject != "apprunner:"+claims.RunnerID {
		return nil, ErrInvalidControlTokenScope
	}
	scope, err := claims.scope()
	if err != nil {
		return nil, err
	}
	return &scope, nil
}

// RunnerScope is the authorization boundary carried by an app-runner control
// token. The tenant and deployment are set together or not at all: an isolated
// runner may act on that one deployment, a shared runner on its whole
// environment.
type RunnerScope struct {
	TenantID      uuid.UUID
	EnvironmentID uuid.UUID
	RunnerID      uuid.UUID
	DeploymentID  uuid.UUID
}

func (s RunnerScope) Validate() error {
	if s.EnvironmentID == uuid.Nil || s.RunnerID == uuid.Nil {
		return ErrInvalidControlTokenScope
	}
	if (s.TenantID != uuid.Nil) != (s.DeploymentID != uuid.Nil) {
		return ErrInvalidControlTokenScope
	}
	return nil
}

func (s RunnerScope) Isolated() bool {
	return s.TenantID != uuid.Nil
}

func (c Claims) scope() (RunnerScope, error) {
	tenantID, err := parseScopeID(c.TenantID)
	if err != nil {
		return RunnerScope{}, err
	}
	environmentID, err := parseScopeID(c.EnvironmentID)
	if err != nil {
		return RunnerScope{}, err
	}
	runnerID, err := parseScopeID(c.RunnerID)
	if err != nil {
		return RunnerScope{}, err
	}
	deploymentID, err := parseScopeID(c.DeploymentID)
	if err != nil {
		return RunnerScope{}, err
	}
	scope := RunnerScope{
		TenantID:      tenantID,
		EnvironmentID: environmentID,
		RunnerID:      runnerID,
		DeploymentID:  deploymentID,
	}
	if err := scope.Validate(); err != nil {
		return RunnerScope{}, err
	}
	return scope, nil
}

func parseScopeID(value string) (uuid.UUID, error) {
	if value == "" {
		return uuid.Nil, nil
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, ErrInvalidControlTokenScope
	}
	return id, nil
}

func formatScopeID(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}

type runnerScopeContextKey struct{}

func ContextWithRunnerScope(ctx context.Context, scope *RunnerScope) context.Context {
	return context.WithValue(ctx, runnerScopeContextKey{}, scope)
}

func RunnerScopeFromContext(ctx context.Context) (*RunnerScope, bool) {
	scope, ok := ctx.Value(runnerScopeContextKey{}).(*RunnerScope)
	return scope, ok && scope != nil
}
