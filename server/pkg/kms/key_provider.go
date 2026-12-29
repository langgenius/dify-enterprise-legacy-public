package kms

import (
	"context"
	"encoding/base64"
)

func isBase64Like(s string) bool {
	_, err := base64.StdEncoding.DecodeString(s)
	return err == nil
}

// KeyProviderType represents the type of key provider backend.
type KeyProviderType string

const (
	// KeyProviderTypeLocal uses per-tenant RSA key pairs stored locally (database/sysconf).
	// This is the default and preserves backward compatibility with existing deployments.
	KeyProviderTypeLocal KeyProviderType = "local"

	// KeyProviderTypeAzureKeyVault uses Azure Key Vault for envelope encryption.
	// Keys are managed by Azure Key Vault; only wrapped (encrypted) DEKs are stored locally.
	KeyProviderTypeAzureKeyVault KeyProviderType = "azure-keyvault"
)

// KeyProviderScope indicates whether a provider manages the enterprise-global
// encryption key or per-workspace keys for credential sync.
type KeyProviderScope string

const (
	// ScopeGlobal means the provider manages a single key used for all
	// enterprise-managed credentials. The key is auto-provisioned at startup.
	// RSA: key pair stored in sysconf. Azure KV: key in the vault.
	ScopeGlobal KeyProviderScope = "global"

	// ScopeWorkspace means the provider uses existing per-workspace keys to
	// re-encrypt credentials during sync to the Dify community DB. No key
	// provisioning is performed; keys are managed by the community instance.
	ScopeWorkspace KeyProviderScope = "workspace"
)

// KeyProvider abstracts credential encryption key management.
//
// Implementations include local RSA key pairs (default) and external KMS
// services such as Azure Key Vault. The interface is designed so that:
//   - Local providers perform crypto locally using key material they manage.
//   - KMS providers delegate crypto to the remote service (envelope encryption).
//
// Key provisioning is NOT part of this interface — it's an internal concern
// handled during construction based on the provider's scope:
//   - ScopeGlobal: key is auto-provisioned at startup (by constructor/factory).
//   - ScopeWorkspace: uses existing keys, no provisioning needed.
//
// All ciphertext produced by Encrypt is self-describing: a provider MUST be
// able to decrypt any ciphertext it produced, even after key rotation.
type KeyProvider interface {
	// Encrypt encrypts plaintext for a tenant.
	// Returns a base64-encoded ciphertext string.
	Encrypt(ctx context.Context, tenantID string, plaintext string) (string, error)

	// Decrypt decrypts a base64-encoded ciphertext string for a tenant.
	// Returns the original plaintext.
	// If the ciphertext appears to be plaintext (e.g., legacy unencrypted data),
	// implementations SHOULD return it as-is rather than failing.
	Decrypt(ctx context.Context, tenantID string, ciphertext string) (string, error)

	// GetDecryptDecoding returns a reusable decoding context for batch decryption.
	// The returned value is opaque and MUST only be passed to DecryptWithDecoding.
	GetDecryptDecoding(ctx context.Context, tenantID string) (any, error)

	// DecryptWithDecoding decrypts using a pre-built decoding context.
	// This avoids repeated key lookups when decrypting multiple values for the same tenant.
	DecryptWithDecoding(ciphertext string, decoding any) (string, error)
}
