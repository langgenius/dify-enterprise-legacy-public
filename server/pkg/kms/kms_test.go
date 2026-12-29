package kms

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"log/slog"
	"strings"
	"testing"
)

// --- Mock RSAKeySource ---

type mockKeySource struct {
	publicKey  string
	privateKey string
}

func (m *mockKeySource) GetTenantPublicKey(_ context.Context, _ string) (string, error) {
	return m.publicKey, nil
}

func (m *mockKeySource) GetTenantPrivateKey(_ context.Context, _ string) (string, error) {
	return m.privateKey, nil
}

func newTestKeyPair(t *testing.T) (privateKeyPEM, publicKeyPEM string) {
	t.Helper()
	priv, pub, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	return ExportPrivateKeyPEM(priv), pub
}

// --- GenerateKeyPair / ExportPrivateKeyPEM ---

func TestGenerateKeyPair(t *testing.T) {
	priv, pubPEM, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if priv == nil {
		t.Fatal("private key is nil")
	}
	if !strings.Contains(pubPEM, "BEGIN PUBLIC KEY") {
		t.Error("public key PEM missing header")
	}

	// Verify the exported PEM can be parsed back
	privPEM := ExportPrivateKeyPEM(priv)
	if !strings.Contains(privPEM, "BEGIN RSA PRIVATE KEY") {
		t.Error("private key PEM missing header")
	}

	parsed, err := ParseRSAPrivateKey(privPEM)
	if err != nil {
		t.Fatalf("ParseRSAPrivateKey failed: %v", err)
	}
	if parsed.D.Cmp(priv.D) != 0 {
		t.Error("parsed private key does not match original")
	}
}

func TestParseRSAPublicKey(t *testing.T) {
	_, pubPEM, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}

	pub, err := ParseRSAPublicKey(pubPEM)
	if err != nil {
		t.Fatalf("ParseRSAPublicKey: %v", err)
	}
	if pub.N == nil {
		t.Error("public key N is nil")
	}
}

func TestParseRSAPublicKey_Invalid(t *testing.T) {
	_, err := ParseRSAPublicKey("not a pem")
	if err == nil {
		t.Error("expected error for invalid PEM")
	}
}

func TestParseRSAPrivateKey_Invalid(t *testing.T) {
	_, err := ParseRSAPrivateKey("not a pem")
	if err == nil {
		t.Error("expected error for invalid PEM")
	}
}

// --- PKCS1OAEPCipher ---

func TestPKCS1OAEPCipher_RoundTrip(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	cipher, err := newOAEPCipher(priv)
	if err != nil {
		t.Fatalf("newOAEPCipher: %v", err)
	}

	msg := []byte("hello OAEP world")
	ct, err := cipher.Encrypt(msg)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	pt, err := cipher.Decrypt(ct)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if string(pt) != string(msg) {
		t.Errorf("got %q, want %q", pt, msg)
	}
}

func TestPKCS1OAEPCipher_PublicKeyOnly(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	// Create cipher with public key only
	cipher, err := NewPKCS1OAEPCipher(&priv.PublicKey, 0, nil, nil)
	if err != nil {
		t.Fatalf("NewPKCS1OAEPCipher: %v", err)
	}

	if !cipher.CanEncrypt() {
		t.Error("should be able to encrypt")
	}
	if cipher.CanDecrypt() {
		t.Error("should not be able to decrypt")
	}

	_, err = cipher.Decrypt([]byte("something"))
	if err == nil {
		t.Error("expected error on decrypt with public key only")
	}
}

// --- Hybrid RSA+AES-EAX ---

func TestHybridRSAEncrypt_RoundTrip(t *testing.T) {
	privPEM, pubPEM := newTestKeyPair(t)

	tests := []struct {
		name      string
		plaintext string
	}{
		{"simple", "hello world"},
		{"empty", ""},
		{"long", strings.Repeat("abcdefghij", 100)},
		{"unicode", "你好世界 🌍"},
		{"special chars", `{"key": "value", "secret": "p@$$w0rd!"}`},
		{"newlines", "line1\nline2\nline3"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ct, err := HybridRSAEncrypt(pubPEM, tt.plaintext)
			if err != nil {
				t.Fatalf("HybridRSAEncrypt: %v", err)
			}

			if tt.plaintext == "" {
				if ct != "" {
					t.Error("expected empty ciphertext for empty plaintext")
				}
				return
			}

			// Ciphertext should be base64
			if _, err := base64.StdEncoding.DecodeString(ct); err != nil {
				t.Errorf("ciphertext is not valid base64: %v", err)
			}

			pt, err := hybridRSADecrypt(privPEM, ct, nil)
			if err != nil {
				t.Fatalf("hybridRSADecrypt: %v", err)
			}
			if pt != tt.plaintext {
				t.Errorf("got %q, want %q", pt, tt.plaintext)
			}
		})
	}
}

func TestHybridRSAEncrypt_DifferentCiphertextEachTime(t *testing.T) {
	_, pubPEM := newTestKeyPair(t)
	plaintext := "same input"

	ct1, _ := HybridRSAEncrypt(pubPEM, plaintext)
	ct2, _ := HybridRSAEncrypt(pubPEM, plaintext)

	if ct1 == ct2 {
		t.Error("expected different ciphertexts due to random AES key and nonce")
	}
}

func TestHybridRSADecrypt_InvalidBase64(t *testing.T) {
	// Non-base64 input is treated as plaintext and returned as-is, without
	// requiring a valid private key (checked before any key parsing).
	logger := slog.Default()
	result, err := hybridRSADecrypt("unused", "not-base64!@#$", logger)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "not-base64!@#$" {
		t.Errorf("expected plaintext passthrough, got %q", result)
	}
}

func TestHybridRSADecrypt_EmptyPrivateKey(t *testing.T) {
	// A value that is valid base64 (i.e. looks like real ciphertext) must report
	// ErrDecryptNotSupported when no private key is available. Non-base64 values
	// are treated as plaintext and short-circuit before the key check.
	ct := base64.StdEncoding.EncodeToString([]byte("some-ciphertext"))
	_, err := hybridRSADecrypt("", ct, nil)
	if err != ErrDecryptNotSupported {
		t.Errorf("expected ErrDecryptNotSupported, got %v", err)
	}
}

// --- NewDecryptDecoder + DecryptWithDecoder ---

func TestDecryptDecoder_BatchDecrypt(t *testing.T) {
	privPEM, pubPEM := newTestKeyPair(t)

	tokens := []string{"token-a", "token-b", "token-c", "secret-key-123"}

	// Encrypt all tokens
	encrypted := make([]string, len(tokens))
	for i, tok := range tokens {
		ct, err := HybridRSAEncrypt(pubPEM, tok)
		if err != nil {
			t.Fatalf("encrypt token %d: %v", i, err)
		}
		encrypted[i] = ct
	}

	// Create decoder once, decrypt all
	decoder, err := NewDecryptDecoder(privPEM)
	if err != nil {
		t.Fatalf("NewDecryptDecoder: %v", err)
	}

	for i, ct := range encrypted {
		pt, err := DecryptWithDecoder(ct, decoder, nil)
		if err != nil {
			t.Fatalf("DecryptWithDecoder[%d]: %v", i, err)
		}
		if pt != tokens[i] {
			t.Errorf("token %d: got %q, want %q", i, pt, tokens[i])
		}
	}
}

func TestDecryptDecoder_EmptyInput(t *testing.T) {
	privPEM, _ := newTestKeyPair(t)
	decoder, err := NewDecryptDecoder(privPEM)
	if err != nil {
		t.Fatalf("NewDecryptDecoder: %v", err)
	}

	pt, err := DecryptWithDecoder("", decoder, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pt != "" {
		t.Errorf("expected empty, got %q", pt)
	}
}

func TestDecryptDecoder_LegacyPlaintext(t *testing.T) {
	privPEM, _ := newTestKeyPair(t)
	decoder, err := NewDecryptDecoder(privPEM)
	if err != nil {
		t.Fatalf("NewDecryptDecoder: %v", err)
	}

	// Non-base64 string should be returned as-is
	pt, err := DecryptWithDecoder("plain-text-value!!", decoder, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pt != "plain-text-value!!" {
		t.Errorf("expected passthrough, got %q", pt)
	}
}

func TestNewDecryptDecoder_EmptyKey(t *testing.T) {
	_, err := NewDecryptDecoder("")
	if err != ErrDecryptNotSupported {
		t.Errorf("expected ErrDecryptNotSupported, got %v", err)
	}
}

// --- RSAKeyProvider ---

func TestRSAKeyProvider_Encrypt(t *testing.T) {
	privPEM, pubPEM := newTestKeyPair(t)
	source := &mockKeySource{publicKey: pubPEM, privateKey: privPEM}
	provider := NewRSAKeyProvider(source, slog.Default())

	ctx := context.Background()

	ct, err := provider.Encrypt(ctx, "tenant-1", "my-secret")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if ct == "" {
		t.Fatal("expected non-empty ciphertext")
	}

	pt, err := provider.Decrypt(ctx, "tenant-1", ct)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if pt != "my-secret" {
		t.Errorf("got %q, want %q", pt, "my-secret")
	}
}

func TestRSAKeyProvider_EmptyPlaintext(t *testing.T) {
	_, pubPEM := newTestKeyPair(t)
	source := &mockKeySource{publicKey: pubPEM}
	provider := NewRSAKeyProvider(source, slog.Default())

	ct, err := provider.Encrypt(context.Background(), "t", "")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if ct != "" {
		t.Errorf("expected empty, got %q", ct)
	}
}

func TestRSAKeyProvider_DecryptNotSupported(t *testing.T) {
	_, pubPEM := newTestKeyPair(t)
	// No private key → decrypt-only source
	source := &mockKeySource{publicKey: pubPEM, privateKey: ""}
	provider := NewRSAKeyProvider(source, slog.Default())

	// Real ciphertext (valid base64) must fail when no private key is available.
	ct, err := HybridRSAEncrypt(pubPEM, "something")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	if _, err := provider.Decrypt(context.Background(), "t", ct); err == nil {
		t.Error("expected error for missing private key")
	}
}

func TestRSAKeyProvider_DecryptLegacyPlaintextWithoutPrivateKey(t *testing.T) {
	_, pubPEM := newTestKeyPair(t)
	// Encrypt-only source (no private key), e.g. WorkspaceTenantKeySource.
	source := &mockKeySource{publicKey: pubPEM, privateKey: ""}
	provider := NewRSAKeyProvider(source, slog.Default())

	// Non-base64 legacy plaintext must be returned as-is without requiring a
	// private key (KeyProvider contract).
	pt, err := provider.Decrypt(context.Background(), "t", "plain-text-value!!")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pt != "plain-text-value!!" {
		t.Errorf("expected plaintext passthrough, got %q", pt)
	}
}

func TestRSAKeyProvider_GetDecryptDecoding(t *testing.T) {
	privPEM, pubPEM := newTestKeyPair(t)
	source := &mockKeySource{publicKey: pubPEM, privateKey: privPEM}
	provider := NewRSAKeyProvider(source, slog.Default())

	ctx := context.Background()

	// Encrypt a few values
	tokens := []string{"val-1", "val-2", "val-3"}
	encrypted := make([]string, len(tokens))
	for i, tok := range tokens {
		ct, err := provider.Encrypt(ctx, "tenant-1", tok)
		if err != nil {
			t.Fatalf("Encrypt[%d]: %v", i, err)
		}
		encrypted[i] = ct
	}

	// Get decoding once
	decoding, err := provider.GetDecryptDecoding(ctx, "tenant-1")
	if err != nil {
		t.Fatalf("GetDecryptDecoding: %v", err)
	}

	// Decrypt all with decoding
	for i, ct := range encrypted {
		pt, err := provider.DecryptWithDecoding(ct, decoding)
		if err != nil {
			t.Fatalf("DecryptWithDecoding[%d]: %v", i, err)
		}
		if pt != tokens[i] {
			t.Errorf("token %d: got %q, want %q", i, pt, tokens[i])
		}
	}
}

func TestRSAKeyProvider_DecryptWithDecoding_InvalidType(t *testing.T) {
	privPEM, pubPEM := newTestKeyPair(t)
	source := &mockKeySource{publicKey: pubPEM, privateKey: privPEM}
	provider := NewRSAKeyProvider(source, slog.Default())

	_, err := provider.DecryptWithDecoding("ciphertext", "not-a-decoder")
	if err == nil {
		t.Error("expected error for invalid decoding type")
	}
}

// --- ObfuscatedToken ---

func TestObfuscatedToken(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"", ""},
		{"short", "********************"},               // <= 8 chars
		{"12345678", "********************"},            // == 8 chars
		{"123456789", "123456************89"},           // 9 chars
		{"sk-abcdefghijklmnop", "sk-abc************op"}, // typical API key
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := ObfuscatedToken(tt.input)
			if got != tt.expected {
				t.Errorf("ObfuscatedToken(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

// --- Cross-compatibility: encrypt with pure function, decrypt with RSAKeyProvider ---

func TestCrossCompatibility_PureFuncAndProvider(t *testing.T) {
	privPEM, pubPEM := newTestKeyPair(t)
	source := &mockKeySource{publicKey: pubPEM, privateKey: privPEM}
	provider := NewRSAKeyProvider(source, slog.Default())
	ctx := context.Background()

	// Encrypt with pure function
	ct, err := HybridRSAEncrypt(pubPEM, "cross-test")
	if err != nil {
		t.Fatalf("HybridRSAEncrypt: %v", err)
	}

	// Decrypt with provider
	pt, err := provider.Decrypt(ctx, "any-tenant", ct)
	if err != nil {
		t.Fatalf("provider.Decrypt: %v", err)
	}
	if pt != "cross-test" {
		t.Errorf("got %q, want %q", pt, "cross-test")
	}

	// Encrypt with provider
	ct2, err := provider.Encrypt(ctx, "any-tenant", "cross-test-2")
	if err != nil {
		t.Fatalf("provider.Encrypt: %v", err)
	}

	// Decrypt with pure function
	pt2, err := hybridRSADecrypt(privPEM, ct2, nil)
	if err != nil {
		t.Fatalf("hybridRSADecrypt: %v", err)
	}
	if pt2 != "cross-test-2" {
		t.Errorf("got %q, want %q", pt2, "cross-test-2")
	}
}
