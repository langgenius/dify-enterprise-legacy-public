// Package jws: HS256 compact-JWS keyed on a kid-indexed key-set seeded from Dify SECRET_KEY.
package jws

import (
	"errors"
	"fmt"
)

const ActiveKidV1 = "dify-shared-v1"

type KeySet struct {
	entries   map[string][]byte
	activeKid string
}

// Empty secret rejected: zero-length HMAC key produces a trivially-forgeable tag.
func NewKeySetFromSharedSecret(secret string) (*KeySet, error) {
	if secret == "" {
		return nil, errors.New("jws: empty shared secret")
	}
	return &KeySet{
		entries:   map[string][]byte{ActiveKidV1: []byte(secret)},
		activeKid: ActiveKidV1,
	}, nil
}

func NewKeySet(entries map[string][]byte, activeKid string) (*KeySet, error) {
	if _, ok := entries[activeKid]; !ok {
		return nil, fmt.Errorf("jws: active kid %q missing from entries", activeKid)
	}
	if len(entries[activeKid]) == 0 {
		return nil, fmt.Errorf("jws: active kid %q has empty secret", activeKid)
	}
	// Defensive copy against caller mutation.
	copied := make(map[string][]byte, len(entries))
	for k, v := range entries {
		b := make([]byte, len(v))
		copy(b, v)
		copied[k] = b
	}
	return &KeySet{entries: copied, activeKid: activeKid}, nil
}

func (ks *KeySet) ActiveKid() string { return ks.activeKid }

func (ks *KeySet) lookup(kid string) ([]byte, bool) {
	b, ok := ks.entries[kid]
	return b, ok
}
