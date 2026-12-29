package biz

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"

	jwspkg "github.com/langgenius/dify-enterprise/pkg/util/jws"
)

type VerifiedSubject struct {
	Email  string
	Issuer string
}

var ErrIssuerEmpty = errors.New("sso_dispatch: external subject issuer must be non-empty")

var ErrIssuerInvalid = errors.New("sso_dispatch: external subject issuer is malformed")

const issuerMaxLength = 512

type ExternalSubjectAssertionClaims struct {
	SubType  string `json:"sub_type"`
	Email    string `json:"email"`
	Issuer   string `json:"issuer"`
	UserCode string `json:"user_code"`
	Nonce    string `json:"nonce"`
}

func SignExternalSubjectAssertion(
	ks *jwspkg.KeySet,
	state State,
	subject VerifiedSubject,
	ttlSeconds int,
) (string, error) {
	if ttlSeconds <= 0 {
		return "", fmt.Errorf("sso_dispatch: assertion ttl must be positive")
	}
	if state.IdPCallbackURL == "" {
		return "", fmt.Errorf("sso_dispatch: device_flow state missing IdPCallbackURL")
	}
	canonicalIssuer, err := CanonicaliseIssuer(subject.Issuer)
	if err != nil {
		return "", err
	}
	payload := ExternalSubjectAssertionClaims{
		SubType:  "sso_identity",
		Email:    subject.Email,
		Issuer:   canonicalIssuer,
		UserCode: state.UserCode,
		Nonce:    state.Nonce,
	}
	return jwspkg.Sign(ks, jwspkg.NewClaims(
		jwspkg.AudExternalSubjectAssertion,
		time.Duration(ttlSeconds)*time.Second,
		payload,
	))
}

// Stable identifier for (subject_email, subject_issuer) namespace —
// lowercase scheme+host on hierarchical URIs so the same logical IdP
// can't yield two distinct rows.
func CanonicaliseIssuer(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", ErrIssuerEmpty
	}
	if len(v) > issuerMaxLength {
		return "", fmt.Errorf("%w: length %d exceeds %d", ErrIssuerInvalid, len(v), issuerMaxLength)
	}
	for _, r := range v {
		if !unicode.IsPrint(r) || unicode.IsControl(r) {
			return "", fmt.Errorf("%w: contains control character", ErrIssuerInvalid)
		}
	}
	if u, err := url.Parse(v); err == nil && u.Scheme != "" && u.Host != "" {
		u.Scheme = strings.ToLower(u.Scheme)
		u.Host = strings.ToLower(u.Host)
		return u.String(), nil
	}
	return v, nil
}

const ssoErrorGeneric = "sso_failed"

func buildDeviceFlowURL(idpCallbackURL string, params url.Values) (string, error) {
	u, err := url.Parse(idpCallbackURL)
	if err != nil {
		return "", fmt.Errorf("sso_dispatch: parse IdPCallbackURL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("sso_dispatch: IdPCallbackURL must be absolute http(s): %q", idpCallbackURL)
	}
	q := u.Query()
	for k, vs := range params {
		for _, v := range vs {
			q.Set(k, v)
		}
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func BuildDeviceFlowRedirect(idpCallbackURL, signedAssertion string) (string, error) {
	return buildDeviceFlowURL(idpCallbackURL, url.Values{"sso_assertion": {signedAssertion}})
}

// BuildDeviceFlowErrorRedirect routes a device-flow SSO failure to the trusted callback URL with the generic error code.
func BuildDeviceFlowErrorRedirect(idpCallbackURL, userCode string) (string, error) {
	params := url.Values{"sso_error": {ssoErrorGeneric}}
	if userCode != "" {
		params.Set("user_code", userCode)
	}
	return buildDeviceFlowURL(idpCallbackURL, params)
}
