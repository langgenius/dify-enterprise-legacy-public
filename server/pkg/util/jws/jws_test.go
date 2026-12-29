package jws

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

type testPayload struct {
	Subject string `json:"subject"`
	UserID  int    `json:"user_id"`
}

func mustKeySet(t *testing.T, secret string) *KeySet {
	t.Helper()
	ks, err := NewKeySetFromSharedSecret(secret)
	if err != nil {
		t.Fatalf("NewKeySetFromSharedSecret: %v", err)
	}
	return ks
}

func TestSignVerify_RoundTripPreservesPayload(t *testing.T) {
	ks := mustKeySet(t, "correct-horse-battery-staple")
	claims := NewClaims(AudStateEnvelope, time.Minute, testPayload{Subject: "user@example.com", UserID: 42})

	token, err := Sign(ks, claims)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if strings.Count(token, ".") != 2 {
		t.Fatalf("expected 3-part compact JWS, got %q", token)
	}

	var got testPayload
	if err := Verify(ks, token, AudStateEnvelope, &got); err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if got.Subject != "user@example.com" || got.UserID != 42 {
		t.Fatalf("payload round-trip lost data: %+v", got)
	}
}

func TestNonExpiringMachineCredentialClaims_RoundTrip(t *testing.T) {
	ks := mustKeySet(t, "machine-credential-secret")
	claims := NewNonExpiringMachineCredentialClaims(
		AudAppRunnerControlToken,
		testPayload{Subject: "runner-1", UserID: 42},
	)

	token, err := Sign(ks, claims)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	sameToken, err := Sign(ks, NewNonExpiringMachineCredentialClaims(AudAppRunnerControlToken, claims.Payload))
	if err != nil {
		t.Fatalf("Sign same credential: %v", err)
	}
	if sameToken != token {
		t.Fatal("same machine credential payload must produce a stable token")
	}
	parts := strings.Split(token, ".")
	var std standardClaims
	if err := decodeSegment(parts[1], &std); err != nil {
		t.Fatalf("decode standard claims: %v", err)
	}
	if std.Iat != 0 || std.Exp != 0 {
		t.Fatalf("machine credential claims = %+v, want no token-managed lifecycle", std)
	}

	var got testPayload
	if err := Verify(ks, token, AudAppRunnerControlToken, &got); err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if got != claims.Payload {
		t.Fatalf("payload = %+v, want %+v", got, claims.Payload)
	}
}

func TestVerify_TamperedPayloadRejected(t *testing.T) {
	ks := mustKeySet(t, "secret")
	token, err := Sign(ks, NewClaims(AudStateEnvelope, time.Minute, testPayload{Subject: "a@b"}))
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	parts := strings.Split(token, ".")
	parts[1] = "AAAA" + parts[1][4:]
	tampered := strings.Join(parts, ".")

	var out testPayload
	if err := Verify(ks, tampered, AudStateEnvelope, &out); err == nil {
		t.Fatal("expected tampered payload to fail verification")
	}
}

func TestVerify_TamperedSignatureRejected(t *testing.T) {
	ks := mustKeySet(t, "secret")
	token, _ := Sign(ks, NewClaims(AudStateEnvelope, time.Minute, testPayload{Subject: "a@b"}))
	parts := strings.Split(token, ".")
	parts[2] = "AAAA"
	var out testPayload
	if err := Verify(ks, strings.Join(parts, "."), AudStateEnvelope, &out); err == nil {
		t.Fatal("expected tampered signature to fail verification")
	}
}

func TestVerify_WrongAudRejected(t *testing.T) {
	ks := mustKeySet(t, "secret")
	token, _ := Sign(ks, NewClaims(AudStateEnvelope, time.Minute, testPayload{Subject: "a@b"}))
	var out testPayload
	if err := Verify(ks, token, AudApprovalGrant, &out); err == nil {
		t.Fatal("expected aud mismatch to fail verification")
	}
}

func TestVerify_ExpiredRejected(t *testing.T) {
	ks := mustKeySet(t, "secret")
	token, err := Sign(ks, NewClaims(AudStateEnvelope, -time.Second, testPayload{Subject: "a@b"}))
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	var out testPayload
	if err := Verify(ks, token, AudStateEnvelope, &out); err == nil {
		t.Fatal("expected expired token to fail verification")
	}
}

func TestVerify_UnknownKidRejected(t *testing.T) {
	signerKS, _ := NewKeySet(map[string][]byte{"other-kid": []byte("k")}, "other-kid")
	verifierKS := mustKeySet(t, "different-secret") // only knows ActiveKidV1
	token, err := Sign(signerKS, NewClaims(AudStateEnvelope, time.Minute, testPayload{Subject: "a"}))
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	var out testPayload
	if err := Verify(verifierKS, token, AudStateEnvelope, &out); err == nil {
		t.Fatal("expected unknown kid to fail verification")
	}
}

func TestVerify_AlgNoneRejected(t *testing.T) {
	ks := mustKeySet(t, "secret")
	hdr, _ := json.Marshal(header{Alg: "none", Kid: ks.ActiveKid(), Typ: "JWT"})
	std, _ := json.Marshal(standardClaims{Aud: AudStateEnvelope, Iat: time.Now().Unix(), Exp: time.Now().Add(time.Minute).Unix()})
	token := base64.RawURLEncoding.EncodeToString(hdr) + "." +
		base64.RawURLEncoding.EncodeToString(std) + "."
	var out testPayload
	if err := Verify(ks, token, AudStateEnvelope, &out); err == nil {
		t.Fatal("expected alg=none to be rejected")
	}
}

func TestSign_RejectsEmptyAud(t *testing.T) {
	ks := mustKeySet(t, "secret")
	claims := NewClaims("", time.Minute, testPayload{})
	if _, err := Sign(ks, claims); err == nil {
		t.Fatal("expected empty aud to be rejected at sign time")
	}
}

func TestMarshalJSON_FlattensPayloadAlongsideStdClaims(t *testing.T) {
	ks := mustKeySet(t, "secret")
	token, _ := Sign(ks, NewClaims(AudStateEnvelope, time.Minute, testPayload{Subject: "a@b", UserID: 7}))
	parts := strings.Split(token, ".")

	var asMap map[string]any
	if err := decodeSegment(parts[1], &asMap); err != nil {
		t.Fatalf("decodeSegment: %v", err)
	}
	for _, required := range []string{"aud", "iat", "exp", "subject", "user_id"} {
		if _, ok := asMap[required]; !ok {
			t.Fatalf("expected flat key %q in payload, got %v", required, asMap)
		}
	}
}
