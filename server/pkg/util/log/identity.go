package log

import (
	"context"
	"log/slog"
	"net/http"

	"google.golang.org/grpc/metadata"
)

// Identity represents the identity context for logging
type Identity struct {
	TenantID string `json:"tenant_id,omitempty"`
	UserID   string `json:"user_id,omitempty"`
	UserType string `json:"user_type,omitempty"`
}

// IsEmpty returns true if identity has no fields set
func (i *Identity) IsEmpty() bool {
	return i == nil || (i.TenantID == "" && i.UserID == "" && i.UserType == "")
}

// LogValue implements slog.LogValuer for structured logging
func (i *Identity) LogValue() slog.Value {
	if i == nil || i.IsEmpty() {
		return slog.Value{}
	}

	attrs := make([]slog.Attr, 0, 3)
	if i.TenantID != "" {
		attrs = append(attrs, slog.String("tenant_id", i.TenantID))
	}
	if i.UserID != "" {
		attrs = append(attrs, slog.String("user_id", i.UserID))
	}
	if i.UserType != "" {
		attrs = append(attrs, slog.String("user_type", i.UserType))
	}
	return slog.GroupValue(attrs...)
}

// identityKey is the context key for identity
type identityKey struct{}

// WithIdentity adds identity to context
func WithIdentity(ctx context.Context, identity *Identity) context.Context {
	if identity == nil || identity.IsEmpty() {
		return ctx
	}
	return context.WithValue(ctx, identityKey{}, identity)
}

// IdentityFromContext extracts identity from context
func IdentityFromContext(ctx context.Context) *Identity {
	if ctx == nil {
		return nil
	}
	if identity, ok := ctx.Value(identityKey{}).(*Identity); ok {
		return identity
	}
	return nil
}

// Header keys for identity extraction
const (
	HeaderTenantID = "X-Tenant-ID"
	HeaderUserID   = "X-User-ID"
	HeaderUserType = "X-User-Type"
)

// httpHeaderKey is the context key for HTTP headers
type httpHeaderKey struct{}

// WithHTTPHeader stores HTTP headers in context for later extraction
func WithHTTPHeader(ctx context.Context, header http.Header) context.Context {
	return context.WithValue(ctx, httpHeaderKey{}, header)
}

// ExtractIdentityFromHTTP extracts identity from HTTP headers stored in context
func ExtractIdentityFromHTTP(ctx context.Context) *Identity {
	if ctx == nil {
		return nil
	}

	header, ok := ctx.Value(httpHeaderKey{}).(http.Header)
	if !ok || header == nil {
		return nil
	}

	identity := &Identity{
		TenantID: header.Get(HeaderTenantID),
		UserID:   header.Get(HeaderUserID),
		UserType: header.Get(HeaderUserType),
	}

	if identity.IsEmpty() {
		return nil
	}
	return identity
}

// ExtractIdentityFromGRPC extracts identity from gRPC metadata
func ExtractIdentityFromGRPC(ctx context.Context) *Identity {
	if ctx == nil {
		return nil
	}

	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil
	}

	identity := &Identity{}

	if vals := md.Get("x-tenant-id"); len(vals) > 0 {
		identity.TenantID = vals[0]
	}
	if vals := md.Get("x-user-id"); len(vals) > 0 {
		identity.UserID = vals[0]
	}
	if vals := md.Get("x-user-type"); len(vals) > 0 {
		identity.UserType = vals[0]
	}

	if identity.IsEmpty() {
		return nil
	}
	return identity
}

// ExtractIdentity extracts identity from context (tries context, then HTTP, then gRPC)
func ExtractIdentity(ctx context.Context) *Identity {
	// First check if identity is already in context
	if identity := IdentityFromContext(ctx); identity != nil {
		return identity
	}

	// Try HTTP headers
	if identity := ExtractIdentityFromHTTP(ctx); identity != nil {
		return identity
	}

	// Try gRPC metadata
	if identity := ExtractIdentityFromGRPC(ctx); identity != nil {
		return identity
	}

	return nil
}
