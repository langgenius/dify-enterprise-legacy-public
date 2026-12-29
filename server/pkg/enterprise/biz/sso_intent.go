package biz

import (
	"fmt"
	"time"

	jwspkg "github.com/langgenius/dify-enterprise/pkg/util/jws"
)

type SSOIntent string

const (
	IntentDeviceFlow SSOIntent = "device_flow"
)

func (s *State) EncodeSigned(ks *jwspkg.KeySet, ttlSeconds int) (string, error) {
	if ttlSeconds <= 0 {
		return "", fmt.Errorf("state: ttl must be positive")
	}
	claims := jwspkg.NewClaims(jwspkg.AudStateEnvelope,
		time.Duration(ttlSeconds)*time.Second, *s)
	return jwspkg.Sign(ks, claims)
}

func DecodeSignedState(ks *jwspkg.KeySet, token string) (State, error) {
	var s State
	if err := jwspkg.Verify(ks, token, jwspkg.AudStateEnvelope, &s); err != nil {
		return State{}, fmt.Errorf("state: verify: %w", err)
	}
	return s, nil
}
