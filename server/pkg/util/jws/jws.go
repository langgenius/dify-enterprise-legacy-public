package jws

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type standardClaims struct {
	Aud string `json:"aud"`
	Iat int64  `json:"iat"`
	Exp int64  `json:"exp"`
}

type Claims[T any] struct {
	standardClaims
	Payload T `json:"-"` // serialized flat via MarshalJSON
}

func NewClaims[T any](aud string, ttl time.Duration, payload T) Claims[T] {
	now := time.Now().UTC()
	return NewClaimsAt(aud, now, now.Add(ttl), payload)
}

func NewClaimsAt[T any](aud string, issuedAt, expiresAt time.Time, payload T) Claims[T] {
	return Claims[T]{
		standardClaims: standardClaims{
			Aud: aud,
			Iat: issuedAt.UTC().Unix(),
			Exp: expiresAt.UTC().Unix(),
		},
		Payload: payload,
	}
}

// NewNonExpiringMachineCredentialClaims creates deterministic claims for a
// long-lived machine credential whose lifecycle is managed outside the token.
func NewNonExpiringMachineCredentialClaims[T any](aud string, payload T) Claims[T] {
	return Claims[T]{
		standardClaims: standardClaims{
			Aud: aud,
		},
		Payload: payload,
	}
}

// Flattens payload + std claims into one object. Payload keys shadow aud/iat/exp on collision;
// callers must not name payload fields aud/iat/exp.
func (c Claims[T]) MarshalJSON() ([]byte, error) {
	payloadBytes, err := json.Marshal(c.Payload)
	if err != nil {
		return nil, err
	}
	stdBytes, err := json.Marshal(c.standardClaims)
	if err != nil {
		return nil, err
	}
	if len(payloadBytes) < 2 || payloadBytes[0] != '{' {
		return nil, errors.New("jws: payload must serialize to a JSON object")
	}
	if len(stdBytes) < 2 || stdBytes[0] != '{' {
		return nil, errors.New("jws: standard claims must serialize to a JSON object")
	}
	inner := payloadBytes[1 : len(payloadBytes)-1]
	if len(inner) == 0 {
		return stdBytes, nil
	}
	out := make([]byte, 0, len(stdBytes)+len(inner)+1)
	out = append(out, stdBytes[:len(stdBytes)-1]...)
	out = append(out, ',')
	out = append(out, inner...)
	out = append(out, '}')
	return out, nil
}

type header struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Typ string `json:"typ"`
}

// HS256 with active kid. No third-party JWS interop — only Verify in this package reads these blobs.
func Sign[T any](ks *KeySet, claims Claims[T]) (string, error) {
	if claims.Aud == "" {
		return "", errors.New("jws: claims.aud is required")
	}
	h := header{Alg: "HS256", Kid: ks.ActiveKid(), Typ: "JWT"}
	secret, ok := ks.lookup(h.Kid)
	if !ok {
		return "", fmt.Errorf("jws: active kid %q not in keyset", h.Kid)
	}
	headerB64, err := encodeSegment(h)
	if err != nil {
		return "", err
	}
	payloadB64, err := encodeSegment(claims)
	if err != nil {
		return "", err
	}
	signing := headerB64 + "." + payloadB64
	sig := hmacSHA256(secret, signing)
	return signing + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// expectedAud must match exactly; pass the aud constant for caller's intent
// (AudStateEnvelope vs AudExternalSubjectAssertion etc) to prevent cross-use replay.
func Verify[T any](ks *KeySet, token string, expectedAud string, out *T) error {
	return VerifyAt(ks, token, expectedAud, time.Now().UTC(), out)
}

func VerifyAt[T any](ks *KeySet, token string, expectedAud string, now time.Time, out *T) error {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return errors.New("jws: malformed token")
	}

	var h header
	if err := decodeSegment(parts[0], &h); err != nil {
		return fmt.Errorf("jws: decode header: %w", err)
	}
	if h.Alg != "HS256" {
		return fmt.Errorf("jws: unsupported alg %q", h.Alg)
	}
	secret, ok := ks.lookup(h.Kid)
	if !ok {
		return fmt.Errorf("jws: unknown kid %q", h.Kid)
	}

	expectedSig := hmacSHA256(secret, parts[0]+"."+parts[1])
	gotSig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return fmt.Errorf("jws: decode signature: %w", err)
	}
	if !hmac.Equal(expectedSig, gotSig) {
		return errors.New("jws: signature mismatch")
	}

	var std standardClaims
	if err := decodeSegment(parts[1], &std); err != nil {
		return fmt.Errorf("jws: decode std claims: %w", err)
	}
	if std.Aud != expectedAud {
		return fmt.Errorf("jws: aud mismatch: got %q, want %q", std.Aud, expectedAud)
	}
	if std.Exp != 0 && now.UTC().Unix() >= std.Exp {
		return errors.New("jws: token expired")
	}

	if err := decodeSegment(parts[1], out); err != nil {
		return fmt.Errorf("jws: decode payload: %w", err)
	}
	return nil
}

func encodeSegment(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func decodeSegment(seg string, out any) error {
	b, err := base64.RawURLEncoding.DecodeString(seg)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func hmacSHA256(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}
