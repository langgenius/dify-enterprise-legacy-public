package biz

import (
	"errors"
	"strings"
	"testing"

	jwspkg "github.com/langgenius/dify-enterprise/pkg/util/jws"
)

func TestSignExternalSubjectAssertion_ProducesValidJWS(t *testing.T) {
	ks, _ := jwspkg.NewKeySetFromSharedSecret("secret")
	state := State{
		IdPCallbackURL: "https://api.example.com/device/sso-complete",
		UserCode:       "ABCD-1234",
		Nonce:          "assertion-nonce",
	}
	subj := VerifiedSubject{Email: "u@ex.com", Issuer: "https://idp.example.com"}

	blob, err := SignExternalSubjectAssertion(ks, state, subj, 300)
	if err != nil {
		t.Fatalf("SignExternalSubjectAssertion: %v", err)
	}
	if strings.Count(blob, ".") != 2 {
		t.Fatalf("not a compact JWS: %q", blob)
	}

	var out ExternalSubjectAssertionClaims
	if err := jwspkg.Verify(ks, blob, jwspkg.AudExternalSubjectAssertion, &out); err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if out.Email != "u@ex.com" || out.Issuer != "https://idp.example.com" ||
		out.UserCode != "ABCD-1234" || out.Nonce != "assertion-nonce" || out.SubType != "sso_identity" {
		t.Fatalf("assertion payload mismatch: %+v", out)
	}
}

func TestSignExternalSubjectAssertion_RejectsMissingIdPCallback(t *testing.T) {
	ks, _ := jwspkg.NewKeySetFromSharedSecret("secret")
	state := State{UserCode: "X"}
	if _, err := SignExternalSubjectAssertion(ks, state, VerifiedSubject{}, 300); err == nil {
		t.Fatal("expected error when IdPCallbackURL empty")
	}
}

func TestSignExternalSubjectAssertion_RejectsEmptyIssuer(t *testing.T) {
	ks, _ := jwspkg.NewKeySetFromSharedSecret("secret")
	state := State{
		IdPCallbackURL: "https://api.example.com/device/sso-complete",
		UserCode:       "ABCD-1234",
		Nonce:          "n",
	}
	_, err := SignExternalSubjectAssertion(ks, state, VerifiedSubject{Email: "u@x"}, 300)
	if !errors.Is(err, ErrIssuerEmpty) {
		t.Fatalf("want ErrIssuerEmpty, got %v", err)
	}
}

func TestCanonicaliseIssuer(t *testing.T) {
	cases := []struct {
		name, in, out string
		err           error
	}{
		{"empty", "", "", ErrIssuerEmpty},
		{"whitespace_only", "  \t ", "", ErrIssuerEmpty},
		{"https_lowercased", "HTTPS://Idp.Example.COM/Path", "https://idp.example.com/Path", nil},
		{"trim_then_lowercase", "  https://IDP.example.com  ", "https://idp.example.com", nil},
		{"urn_passthrough", "urn:idp:example:saml", "urn:idp:example:saml", nil},
		{"opaque_passthrough", "okta-tenant-acme", "okta-tenant-acme", nil},
		{"control_char_rejected", "https://idp.example.com\nevil", "", ErrIssuerInvalid},
		{"length_cap", strings.Repeat("a", issuerMaxLength+1), "", ErrIssuerInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CanonicaliseIssuer(tc.in)
			if tc.err != nil {
				if !errors.Is(err, tc.err) {
					t.Fatalf("want %v, got err=%v val=%q", tc.err, err, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got != tc.out {
				t.Fatalf("got %q want %q", got, tc.out)
			}
		})
	}
}

func TestBuildDeviceFlowRedirect_AppendsAssertionQueryParam(t *testing.T) {
	r, err := BuildDeviceFlowRedirect("https://api.example.com/device/sso-complete", "blob.blob.blob")
	if err != nil {
		t.Fatalf("BuildDeviceFlowRedirect: %v", err)
	}
	if !strings.Contains(r, "sso_assertion=blob.blob.blob") {
		t.Fatalf("target missing sso_assertion: %q", r)
	}
}

func TestBuildDeviceFlowRedirect_PreservesExistingQuery(t *testing.T) {
	r, err := BuildDeviceFlowRedirect("https://api.example.com/device/sso-complete?ret=1", "X")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !strings.Contains(r, "ret=1") || !strings.Contains(r, "sso_assertion=X") {
		t.Fatalf("existing query lost: %q", r)
	}
}

func TestBuildDeviceFlowErrorRedirect_SetsGenericErrorAndUserCode(t *testing.T) {
	r, err := BuildDeviceFlowErrorRedirect("https://api.example.com/openapi/v1/oauth/device/sso-complete", "ABCD-1234")
	if err != nil {
		t.Fatalf("BuildDeviceFlowErrorRedirect: %v", err)
	}
	if !strings.Contains(r, "sso_error=sso_failed") {
		t.Fatalf("target missing sso_error=sso_failed: %q", r)
	}
	if !strings.Contains(r, "user_code=ABCD-1234") {
		t.Fatalf("target missing user_code: %q", r)
	}
}

func TestBuildDeviceFlowErrorRedirect_OmitsEmptyUserCode(t *testing.T) {
	r, err := BuildDeviceFlowErrorRedirect("https://api.example.com/sso-complete", "")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if strings.Contains(r, "user_code=") {
		t.Fatalf("user_code must be omitted when empty: %q", r)
	}
	if !strings.Contains(r, "sso_error=sso_failed") {
		t.Fatalf("missing sso_error: %q", r)
	}
}

func TestBuildDeviceFlowErrorRedirect_RejectsRelativeURL(t *testing.T) {
	if _, err := BuildDeviceFlowErrorRedirect("/sso-complete", "X"); err == nil {
		t.Fatal("expected error for non-absolute idpCallbackURL")
	}
}
