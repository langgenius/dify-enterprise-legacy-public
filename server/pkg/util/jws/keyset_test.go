package jws

import (
	"testing"
)

func TestNewKeySetFromSharedSecret_ValidSecretProducesActiveKid(t *testing.T) {
	ks, err := NewKeySetFromSharedSecret("hunter2-shared")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ks.ActiveKid() != ActiveKidV1 {
		t.Fatalf("active kid = %q, want %q", ks.ActiveKid(), ActiveKidV1)
	}
	if b, ok := ks.lookup(ActiveKidV1); !ok || string(b) != "hunter2-shared" {
		t.Fatalf("secret not stored under active kid: ok=%v bytes=%q", ok, b)
	}
}

func TestNewKeySetFromSharedSecret_EmptySecretRejected(t *testing.T) {
	if _, err := NewKeySetFromSharedSecret(""); err == nil {
		t.Fatal("expected error for empty secret, got nil")
	}
}

func TestNewKeySet_MissingActiveKidRejected(t *testing.T) {
	_, err := NewKeySet(map[string][]byte{"other": []byte("x")}, "absent")
	if err == nil {
		t.Fatal("expected error when active kid missing from entries")
	}
}

func TestNewKeySet_EmptyActiveSecretRejected(t *testing.T) {
	_, err := NewKeySet(map[string][]byte{"a": {}}, "a")
	if err == nil {
		t.Fatal("expected error when active kid secret is empty")
	}
}

func TestNewKeySet_InputMapIsCopied(t *testing.T) {
	original := map[string][]byte{"a": []byte("secret")}
	ks, err := NewKeySet(original, "a")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	original["a"][0] = 'X'
	original["b"] = []byte("injected")

	if b, _ := ks.lookup("a"); string(b) != "secret" {
		t.Fatalf("mutation of caller's byte slice leaked into keyset: %q", b)
	}
	if _, ok := ks.lookup("b"); ok {
		t.Fatal("new entry added to caller's map must not appear in keyset")
	}
}
