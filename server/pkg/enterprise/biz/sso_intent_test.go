package biz

import (
	"strings"
	"testing"

	jwspkg "github.com/langgenius/dify-enterprise/pkg/util/jws"
)

func TestState_LegacyEncodeDecodeRoundTrip(t *testing.T) {
	s := State{
		RedirectURL: "http://example.com/app",
		AppCode:     "app-123",
		Intent:      IntentDeviceFlow,
		UserCode:    "ABCD-1234",
	}
	encoded, err := s.Encoded()
	if err != nil {
		t.Fatalf("Encoded: %v", err)
	}
	decoded, err := DecodeBase64State(encoded)
	if err != nil {
		t.Fatalf("DecodeBase64State: %v", err)
	}
	if decoded != s {
		t.Fatalf("round-trip mismatch: got %+v want %+v", decoded, s)
	}
}

func TestState_SignedEncodeDecodeRoundTrip(t *testing.T) {
	ks, err := jwspkg.NewKeySetFromSharedSecret("test-shared-secret")
	if err != nil {
		t.Fatalf("NewKeySetFromSharedSecret: %v", err)
	}
	s := State{
		Intent:         IntentDeviceFlow,
		UserCode:       "ABCD-1234",
		Nonce:          "abc123",
		IdPCallbackURL: "https://api.example.com/device/sso-complete",
	}
	token, err := s.EncodeSigned(ks, 300)
	if err != nil {
		t.Fatalf("EncodeSigned: %v", err)
	}
	if strings.Count(token, ".") != 2 {
		t.Fatalf("not a compact JWS: %q", token)
	}
	decoded, err := DecodeSignedState(ks, token)
	if err != nil {
		t.Fatalf("DecodeSignedState: %v", err)
	}
	if decoded.Intent != s.Intent || decoded.UserCode != s.UserCode ||
		decoded.Nonce != s.Nonce || decoded.IdPCallbackURL != s.IdPCallbackURL {
		t.Fatalf("round-trip lost fields: got %+v want %+v", decoded, s)
	}
}

func TestState_DecodeSigned_TamperedRejected(t *testing.T) {
	ks, _ := jwspkg.NewKeySetFromSharedSecret("secret")
	s := State{Intent: IntentDeviceFlow, UserCode: "ABCD-1234"}
	token, _ := s.EncodeSigned(ks, 300)
	parts := strings.Split(token, ".")
	parts[1] = "AAAA" + parts[1][4:]
	tampered := strings.Join(parts, ".")
	if _, err := DecodeSignedState(ks, tampered); err == nil {
		t.Fatal("expected tampered state to fail verification")
	}
}

func TestState_EncodeSigned_RejectsZeroTTL(t *testing.T) {
	ks, _ := jwspkg.NewKeySetFromSharedSecret("secret")
	s := State{Intent: IntentDeviceFlow}
	if _, err := s.EncodeSigned(ks, 0); err == nil {
		t.Fatal("expected EncodeSigned to reject ttl=0")
	}
}
