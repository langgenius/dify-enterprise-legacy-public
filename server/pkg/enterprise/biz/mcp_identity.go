package biz

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/golang-jwt/jwt/v5"
)

var ErrInvalidIdentityToken = errors.New("invalid_identity_token")

type MCPIdentityProvider struct {
	IssuerURL  string
	ClientID   string
	HTTPClient *http.Client
}

type MCPIdentityVerifier interface {
	Verify(ctx context.Context, rawToken string) (string, error)
}

type mcpIdentityVerifier struct {
	providers func(ctx context.Context) ([]MCPIdentityProvider, error)
}

func NewMCPIdentityVerifier(sysUC *SysConfigUsecase) MCPIdentityVerifier {
	return &mcpIdentityVerifier{providers: sysUC.MCPIdentityProviders}
}

func (v *mcpIdentityVerifier) Verify(ctx context.Context, rawToken string) (string, error) {
	providers, err := v.providers(ctx)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrSSODisabled, err)
	}
	if len(providers) == 0 {
		return "", fmt.Errorf("%w: no OIDC IdP is configured", ErrSSODisabled)
	}
	// Only an id_token from a configured OIDC IdP identifies the user: its
	// issuer picks the IdP, whose JWKS and client ID then verify it.
	issuer := unverifiedClaims(rawToken).Issuer
	var idpErr error
	rejected := fmt.Errorf("%w: not an id_token from a configured OIDC IdP", ErrInvalidIdentityToken)
	for _, p := range providers {
		if issuer == "" || !issuedBy(p, issuer) {
			continue
		}
		email, err := emailFromIDToken(ctx, p, rawToken)
		switch {
		case err == nil:
			return email, nil
		case errors.Is(err, ErrInvalidIdentityToken):
			rejected = err
		default:
			idpErr = err
		}
	}
	if idpErr != nil {
		return "", idpErr
	}
	return "", rejected
}

func unverifiedClaims(rawToken string) jwt.RegisteredClaims {
	var claims jwt.RegisteredClaims
	if _, _, err := jwt.NewParser().ParseUnverified(rawToken, &claims); err != nil {
		return jwt.RegisteredClaims{}
	}
	return claims
}

func issuedBy(p MCPIdentityProvider, issuer string) bool {
	return p.IssuerURL == issuer || p.IssuerURL == "https://accounts.google.com" && issuer == "accounts.google.com"
}

type idpFailureRecorder struct {
	base http.RoundTripper
	err  error
}

func (t *idpFailureRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	resp, err := base.RoundTrip(req)
	switch {
	case err != nil:
		t.err = err
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError:
		t.err = fmt.Errorf("%s returned %s", req.URL.Redacted(), resp.Status)
	}
	return resp, err
}

func emailFromIDToken(ctx context.Context, p MCPIdentityProvider, rawToken string) (string, error) {
	recorder := &idpFailureRecorder{base: p.HTTPClient.Transport}
	client := *p.HTTPClient
	client.Transport = recorder
	ctx = oidc.ClientContext(ctx, &client)
	provider, err := oidc.NewProvider(ctx, p.IssuerURL)
	if err != nil {
		return "", err
	}
	idToken, err := provider.Verifier(&oidc.Config{ClientID: p.ClientID}).Verify(ctx, rawToken)
	if err != nil {
		// go-oidc fetches JWKS in the background and returns early on
		// cancellation, so the recorder may still be written to.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		if recorder.err != nil {
			return "", fmt.Errorf("IdP unavailable: %w", recorder.err)
		}
		return "", fmt.Errorf("%w: %w", ErrInvalidIdentityToken, err)
	}
	var claims struct {
		Email string `json:"email"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidIdentityToken, err)
	}
	if claims.Email == "" {
		return "", fmt.Errorf("%w: no email claim", ErrInvalidIdentityToken)
	}
	return claims.Email, nil
}
