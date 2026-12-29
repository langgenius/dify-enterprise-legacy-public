package oidcemail

import (
	"context"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

func Resolve(ctx context.Context, provider *oidc.Provider, clientID string, token *oauth2.Token) (string, error) {
	userInfo, userInfoErr := provider.UserInfo(ctx, oauth2.StaticTokenSource(token))
	if userInfoErr == nil && userInfo.Email != "" {
		return userInfo.Email, nil
	}
	if email := emailFromIDToken(ctx, provider, clientID, token); email != "" {
		return email, nil
	}
	return "", userInfoErr
}

func emailFromIDToken(ctx context.Context, provider *oidc.Provider, clientID string, token *oauth2.Token) string {
	raw, ok := token.Extra("id_token").(string)
	if !ok || raw == "" {
		return ""
	}
	idToken, err := provider.Verifier(&oidc.Config{ClientID: clientID}).Verify(ctx, raw)
	if err != nil {
		return ""
	}
	var claims struct {
		Email string `json:"email"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return ""
	}
	return claims.Email
}
