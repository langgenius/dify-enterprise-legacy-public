package jwtctx

import (
	"context"

	kratosJwt "github.com/go-kratos/kratos/contrib/middleware/jwt/v3"
	"github.com/golang-jwt/jwt/v5"
)

// NewContext puts JWT claims into context.
// Delegates to the official kratos contrib/middleware/jwt package.
func NewContext(ctx context.Context, info jwt.Claims) context.Context {
	return kratosJwt.NewContext(ctx, info)
}

// FromContext extracts JWT claims from context.
// Delegates to the official kratos contrib/middleware/jwt package.
func FromContext(ctx context.Context) (token jwt.Claims, ok bool) {
	return kratosJwt.FromContext(ctx)
}
