package jwtctx

import (
	"context"
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

func TestNewContextAndFromContext(t *testing.T) {
	claims := &jwt.MapClaims{"user_id": "abc123"}
	ctx := NewContext(context.Background(), claims)

	got, ok := FromContext(ctx)
	if !ok {
		t.Fatal("FromContext returned ok=false, want true")
	}
	mc, ok := got.(*jwt.MapClaims)
	if !ok {
		t.Fatalf("got type %T, want *jwt.MapClaims", got)
	}
	if (*mc)["user_id"] != "abc123" {
		t.Fatalf("got user_id=%v, want abc123", (*mc)["user_id"])
	}
}

func TestFromContext_Empty(t *testing.T) {
	_, ok := FromContext(context.Background())
	if ok {
		t.Fatal("FromContext on empty context returned ok=true, want false")
	}
}

func TestRegisteredClaims(t *testing.T) {
	claims := &jwt.RegisteredClaims{
		Issuer:  "test",
		Subject: "user-42",
	}
	ctx := NewContext(context.Background(), claims)

	got, ok := FromContext(ctx)
	if !ok {
		t.Fatal("FromContext returned ok=false")
	}
	rc, ok := got.(*jwt.RegisteredClaims)
	if !ok {
		t.Fatalf("got type %T, want *jwt.RegisteredClaims", got)
	}
	if rc.Subject != "user-42" {
		t.Fatalf("got Subject=%q, want user-42", rc.Subject)
	}
}
