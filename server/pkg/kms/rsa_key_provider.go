package kms

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
)

var (
	// ErrDecryptNotSupported is returned when decrypt is called on a provider
	// that only supports encryption (e.g., tenant key provider without private key).
	ErrDecryptNotSupported = errors.New("decrypt not supported by this key provider")
)

// RSAKeySource provides RSA PEM key material for a tenant.
// Implemented by GlobalTenantKeySource and WorkspaceTenantKeySource.
type RSAKeySource interface {
	GetTenantPublicKey(ctx context.Context, tenantID string) (string, error)
	GetTenantPrivateKey(ctx context.Context, tenantID string) (string, error)
}

// RSAKeyProvider implements KeyProvider using local RSA key pairs
// with the existing RSA+AES-EAX hybrid encryption scheme.
//
// It wraps an RSAKeySource (which may read from sysconf, workspace, etc.)
// and uses the crypto primitives defined in rsa_crypto.go and pkcs1_oaep.go.
type RSAKeyProvider struct {
	keySource RSAKeySource
	logger    *slog.Logger
}

// NewRSAKeyProvider creates a new RSAKeyProvider that wraps an existing key source.
func NewRSAKeyProvider(keySource RSAKeySource, logger *slog.Logger) *RSAKeyProvider {
	return &RSAKeyProvider{
		keySource: keySource,
		logger:    logger,
	}
}

// Encrypt encrypts plaintext using RSA+AES-EAX hybrid encryption.
// Returns a base64-encoded ciphertext string.
func (p *RSAKeyProvider) Encrypt(ctx context.Context, tenantID string, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}

	publicKeyPEM, err := p.keySource.GetTenantPublicKey(ctx, tenantID)
	if err != nil {
		return "", fmt.Errorf("failed to get tenant public key: %w", err)
	}

	return HybridRSAEncrypt(publicKeyPEM, plaintext)
}

// Decrypt decrypts a base64-encoded ciphertext string.
func (p *RSAKeyProvider) Decrypt(ctx context.Context, tenantID string, ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}

	privateKeyPEM, err := p.keySource.GetTenantPrivateKey(ctx, tenantID)
	if err != nil {
		return "", fmt.Errorf("failed to get private key: %w", err)
	}

	// hybridRSADecrypt returns non-base64 (legacy plaintext) values as-is
	// before touching the private key.
	return hybridRSADecrypt(privateKeyPEM, ciphertext, p.logger)
}

// GetDecryptDecoding returns a reusable RSA decrypt context for batch operations.
// Returns ErrDecryptNotSupported if the key source has no private key.
func (p *RSAKeyProvider) GetDecryptDecoding(ctx context.Context, tenantID string) (any, error) {
	privateKeyPEM, err := p.keySource.GetTenantPrivateKey(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("failed to get private key: %w", err)
	}

	decoder, err := NewDecryptDecoder(privateKeyPEM)
	if err != nil {
		return nil, err
	}
	return decoder, nil
}

// DecryptWithDecoding decrypts using a pre-built RSA decode context.
// The decoding parameter must be an *EncryptDecoder from GetDecryptDecoding.
func (p *RSAKeyProvider) DecryptWithDecoding(ciphertext string, decoding any) (string, error) {
	if ciphertext == "" {
		return "", nil
	}

	decoder, ok := decoding.(*EncryptDecoder)
	if !ok {
		return "", fmt.Errorf("invalid decoding type: expected *kms.EncryptDecoder, got %T", decoding)
	}

	return DecryptWithDecoder(ciphertext, decoder, p.logger)
}

// --- Pure RSA+AES-EAX encryption functions ---
// Stateless functions that take PEM key material directly.

// HybridRSAEncrypt encrypts plaintext using RSA+AES-EAX hybrid encryption.
// publicKeyPEM is the PEM-encoded RSA public key.
// Returns a base64-encoded ciphertext string.
func HybridRSAEncrypt(publicKeyPEM string, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}

	publicKey, err := ParseRSAPublicKey(publicKeyPEM)
	if err != nil {
		return "", fmt.Errorf("failed to parse public key: %w", err)
	}

	encryptedData, err := hybridEncrypt([]byte(plaintext), publicKey)
	if err != nil {
		return "", fmt.Errorf("failed to encrypt: %w", err)
	}

	return base64.StdEncoding.EncodeToString(encryptedData), nil
}

// hybridRSADecrypt decrypts a base64-encoded ciphertext using RSA+AES-EAX.
// privateKeyPEM is the PEM-encoded RSA private key.
// If the ciphertext appears to be plaintext (base64 decode fails), returns it as-is.
func hybridRSADecrypt(privateKeyPEM string, ciphertext string, logger *slog.Logger) (string, error) {
	if ciphertext == "" {
		return "", nil
	}

	if !isBase64Like(ciphertext) {
		if logger != nil {
			logger.Warn("hybridRSADecrypt: value appears to be plaintext (not base64), using as-is",
				"ciphertext_len", len(ciphertext))
		}
		return ciphertext, nil
	}

	encryptedData, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", fmt.Errorf("base64 decode: %w", err)
	}

	decoder, err := NewDecryptDecoder(privateKeyPEM)
	if err != nil {
		return "", err
	}

	decrypted, err := HybridDecryptWithDecoder(encryptedData, decoder)
	if err != nil {
		return "", fmt.Errorf("failed to decrypt: %w", err)
	}
	return string(decrypted), nil
}

// NewDecryptDecoder creates a reusable decrypt context from a PEM private key.
// Use with DecryptWithDecoder for batch decryption to avoid re-parsing the key.
func NewDecryptDecoder(privateKeyPEM string) (*EncryptDecoder, error) {
	if privateKeyPEM == "" {
		return nil, ErrDecryptNotSupported
	}

	privateKey, err := ParseRSAPrivateKey(privateKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("failed to parse private key: %w", err)
	}

	oaepCipher, err := newOAEPCipher(privateKey)
	if err != nil {
		return nil, fmt.Errorf("failed to create OAEP cipher: %w", err)
	}

	return &EncryptDecoder{
		RSAKey:     privateKey,
		RSAPublic:  &privateKey.PublicKey,
		OAEPCipher: oaepCipher,
	}, nil
}

// DecryptWithDecoder decrypts a base64-encoded ciphertext using a pre-built decoder.
// If the ciphertext appears to be plaintext (not base64), returns it as-is.
func DecryptWithDecoder(ciphertext string, decoder *EncryptDecoder, logger *slog.Logger) (string, error) {
	if ciphertext == "" {
		return "", nil
	}

	// If not base64, treat as plaintext (legacy data) and return as-is.
	if !isBase64Like(ciphertext) {
		if logger != nil {
			logger.Warn("DecryptWithDecoder: value appears to be plaintext (not base64), using as-is",
				"ciphertext_len", len(ciphertext))
		}
		return ciphertext, nil
	}

	encryptedData, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", fmt.Errorf("base64 decode: %w", err)
	}

	decrypted, err := HybridDecryptWithDecoder(encryptedData, decoder)
	if err != nil {
		return "", fmt.Errorf("failed to decrypt: %w", err)
	}
	return string(decrypted), nil
}
