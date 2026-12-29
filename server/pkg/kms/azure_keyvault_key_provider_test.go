package kms

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/security/keyvault/azkeys"
)

// fakeTransport implements policy.Transporter (azcore's Transport interface)
// to intercept HTTP calls and simulate Azure Key Vault responses.
type fakeTransport struct {
	privateKey *rsa.PrivateKey
	keyName    string
	keyVersion string
	vaultURL   string
}

func (t *fakeTransport) Do(req *http.Request) (*http.Response, error) {
	path := req.URL.Path

	// Handle authentication challenge (Azure KV requires a 401 first)
	if req.Header.Get("Authorization") == "" {
		w := httptest.NewRecorder()
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer authorization="%s/auth", resource="%s"`, t.vaultURL, t.vaultURL))
		w.WriteHeader(http.StatusUnauthorized)
		return w.Result(), nil
	}

	switch {
	case strings.Contains(path, "/keys/"+t.keyName+"/create"):
		return t.handleCreateKey(req)
	case strings.Contains(path, "/keys/"+t.keyName+"/versions"):
		return t.handleListVersions(req)
	case strings.Contains(path, "/wrapkey"):
		return t.handleWrapKey(req)
	case strings.Contains(path, "/unwrapkey"):
		return t.handleUnwrapKey(req)
	case strings.Contains(path, "/keys/"+t.keyName) && req.Method == http.MethodGet:
		return t.handleGetKey(req)
	default:
		w := httptest.NewRecorder()
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.WriteString(fmt.Sprintf(`{"error":{"code":"NotFound","message":"path %s not found"}}`, path))
		return w.Result(), nil
	}
}

func (t *fakeTransport) handleGetKey(_ *http.Request) (*http.Response, error) {
	kid := fmt.Sprintf("%s/keys/%s/%s", t.vaultURL, t.keyName, t.keyVersion)
	body := fmt.Sprintf(`{"key":{"kid":"%s","kty":"RSA","key_size":2048},"attributes":{"enabled":true,"created":%d}}`,
		kid, time.Now().Unix())
	return jsonResponse(http.StatusOK, body), nil
}

func (t *fakeTransport) handleCreateKey(_ *http.Request) (*http.Response, error) {
	kid := fmt.Sprintf("%s/keys/%s/%s", t.vaultURL, t.keyName, t.keyVersion)
	body := fmt.Sprintf(`{"key":{"kid":"%s","kty":"RSA","key_size":2048},"attributes":{"enabled":true,"created":%d}}`,
		kid, time.Now().Unix())
	return jsonResponse(http.StatusOK, body), nil
}

func (t *fakeTransport) handleListVersions(_ *http.Request) (*http.Response, error) {
	kid := fmt.Sprintf("%s/keys/%s/%s", t.vaultURL, t.keyName, t.keyVersion)
	body := fmt.Sprintf(`{"value":[{"kid":"%s","attributes":{"enabled":true,"created":%d}}]}`,
		kid, time.Now().Unix())
	return jsonResponse(http.StatusOK, body), nil
}

func (t *fakeTransport) handleWrapKey(req *http.Request) (*http.Response, error) {
	var params struct {
		Alg   string `json:"alg"`
		Value string `json:"value"`
	}
	bodyBytes, _ := io.ReadAll(req.Body)
	if err := json.Unmarshal(bodyBytes, &params); err != nil {
		return jsonResponse(http.StatusBadRequest, `{"error":{"message":"invalid json"}}`), nil
	}

	// Decode base64url value (Azure SDK sends base64url-encoded bytes)
	plainKey, err := base64.RawURLEncoding.DecodeString(params.Value)
	if err != nil {
		return jsonResponse(http.StatusBadRequest, `{"error":{"message":"invalid base64url value"}}`), nil
	}

	// Wrap (encrypt) using RSA-OAEP-256
	wrapped, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, &t.privateKey.PublicKey, plainKey, nil)
	if err != nil {
		return jsonResponse(http.StatusInternalServerError, fmt.Sprintf(`{"error":{"message":"%s"}}`, err)), nil
	}

	kid := fmt.Sprintf("%s/keys/%s/%s", t.vaultURL, t.keyName, t.keyVersion)
	result := base64.RawURLEncoding.EncodeToString(wrapped)
	body := fmt.Sprintf(`{"kid":"%s","value":"%s"}`, kid, result)
	return jsonResponse(http.StatusOK, body), nil
}

func (t *fakeTransport) handleUnwrapKey(req *http.Request) (*http.Response, error) {
	var params struct {
		Alg   string `json:"alg"`
		Value string `json:"value"`
	}
	bodyBytes, _ := io.ReadAll(req.Body)
	if err := json.Unmarshal(bodyBytes, &params); err != nil {
		return jsonResponse(http.StatusBadRequest, `{"error":{"message":"invalid json"}}`), nil
	}

	wrapped, err := base64.RawURLEncoding.DecodeString(params.Value)
	if err != nil {
		return jsonResponse(http.StatusBadRequest, `{"error":{"message":"invalid base64url value"}}`), nil
	}

	// Unwrap (decrypt) using RSA-OAEP-256
	plainKey, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, t.privateKey, wrapped, nil)
	if err != nil {
		return jsonResponse(http.StatusInternalServerError, fmt.Sprintf(`{"error":{"message":"unwrap failed: %s"}}`, err)), nil
	}

	kid := fmt.Sprintf("%s/keys/%s/%s", t.vaultURL, t.keyName, t.keyVersion)
	result := base64.RawURLEncoding.EncodeToString(plainKey)
	body := fmt.Sprintf(`{"kid":"%s","value":"%s"}`, kid, result)
	return jsonResponse(http.StatusOK, body), nil
}

func jsonResponse(status int, body string) *http.Response {
	w := httptest.NewRecorder()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.WriteString(body)
	return w.Result()
}

// fakeCredential satisfies azcore.TokenCredential for testing.
type fakeCredential struct{}

func (f *fakeCredential) GetToken(_ context.Context, _ policy.TokenRequestOptions) (azcore.AccessToken, error) {
	return azcore.AccessToken{Token: "fake-token", ExpiresOn: time.Now().Add(1 * time.Hour)}, nil
}

func newTestProvider(t *testing.T) *AzureKeyVaultKeyProvider {
	t.Helper()

	// Generate RSA key for the fake vault
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}

	keyName := "dify-enterprise-test"
	keyVersion := "v1-abc123"
	vaultURL := "https://fake-vault.vault.azure.net"

	transport := &fakeTransport{
		privateKey: privKey,
		keyName:    keyName,
		keyVersion: keyVersion,
		vaultURL:   vaultURL,
	}

	client, err := azkeys.NewClient(vaultURL, &fakeCredential{}, &azkeys.ClientOptions{
		ClientOptions: azcore.ClientOptions{
			Transport: transport,
		},
		DisableChallengeResourceVerification: true,
	})
	if err != nil {
		t.Fatalf("create azkeys client: %v", err)
	}

	logger := slog.Default()
	provider := newAzureKeyVaultKeyProviderWithClient(client, keyName, 2048, logger)
	return provider
}

func TestAzureKV_EncryptDecrypt_RoundTrip(t *testing.T) {
	provider := newTestProvider(t)
	ctx := context.Background()

	tests := []struct {
		name      string
		plaintext string
	}{
		{"simple", "hello world"},
		{"empty", ""},
		{"unicode", "你好世界"},
		{"special chars", `key=abc123!@#$%^&*()_+-=[]{}|;:',.<>?/~"`},
		{"long text", strings.Repeat("abcdefghij", 1000)},
		{"json", `{"api_key":"sk-test-12345","endpoint":"https://api.example.com"}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			encrypted, err := provider.Encrypt(ctx, "any-tenant-id", tc.plaintext)
			if tc.plaintext == "" {
				if err != nil {
					t.Fatalf("Encrypt empty: %v", err)
				}
				if encrypted != "" {
					t.Fatalf("expected empty ciphertext for empty plaintext, got %q", encrypted)
				}
				return
			}
			if err != nil {
				t.Fatalf("Encrypt: %v", err)
			}

			if encrypted == tc.plaintext {
				t.Fatal("ciphertext equals plaintext")
			}

			// tenantID is ignored for decryption too
			decrypted, err := provider.Decrypt(ctx, "different-tenant-id", encrypted)
			if err != nil {
				t.Fatalf("Decrypt: %v", err)
			}
			if decrypted != tc.plaintext {
				t.Fatalf("round-trip mismatch: got %q, want %q", decrypted, tc.plaintext)
			}
		})
	}
}

func TestAzureKV_TenantIDIgnored(t *testing.T) {
	provider := newTestProvider(t)
	ctx := context.Background()

	// Encrypt with one tenant ID
	encrypted, err := provider.Encrypt(ctx, "tenant-A", "secret-value")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	// Decrypt with a different tenant ID — should still work
	decrypted, err := provider.Decrypt(ctx, "tenant-B", encrypted)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if decrypted != "secret-value" {
		t.Fatalf("got %q, want %q", decrypted, "secret-value")
	}
}

func TestAzureKV_DifferentCiphertextEachTime(t *testing.T) {
	provider := newTestProvider(t)
	ctx := context.Background()

	plaintext := "same-input"
	ct1, err := provider.Encrypt(ctx, "", plaintext)
	if err != nil {
		t.Fatalf("Encrypt 1: %v", err)
	}
	ct2, err := provider.Encrypt(ctx, "", plaintext)
	if err != nil {
		t.Fatalf("Encrypt 2: %v", err)
	}

	if ct1 == ct2 {
		t.Fatal("two encryptions of same plaintext produced identical ciphertext")
	}

	// Both should decrypt to the same value
	d1, _ := provider.Decrypt(ctx, "", ct1)
	d2, _ := provider.Decrypt(ctx, "", ct2)
	if d1 != plaintext || d2 != plaintext {
		t.Fatal("decryption failed for one of the ciphertexts")
	}
}

func TestAzureKV_EnvelopeFormat(t *testing.T) {
	provider := newTestProvider(t)
	ctx := context.Background()

	encrypted, err := provider.Encrypt(ctx, "", "test-data")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	// Decode base64
	raw, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		t.Fatalf("base64 decode: %v", err)
	}

	// Check HYBRID: prefix
	if !strings.HasPrefix(string(raw), HybridPrefix) {
		t.Fatalf("missing HYBRID: prefix, got %q...", string(raw[:min(20, len(raw))]))
	}

	// Check envelope version
	body := raw[len(HybridPrefix):]
	if body[0] != envelopeVersion {
		t.Fatalf("envelope version = %d, want %d", body[0], envelopeVersion)
	}

	// Parse and verify metadata
	meta, _, nonce, tag, ciphertext, err := parseEnvelope(raw)
	if err != nil {
		t.Fatalf("parseEnvelope: %v", err)
	}

	if meta.WrapAlg != defaultWrapAlgorithm {
		t.Fatalf("wrap_alg = %q, want %q", meta.WrapAlg, defaultWrapAlgorithm)
	}
	if meta.KeyVersion == "" {
		t.Fatal("key_version is empty")
	}
	if len(nonce) != EAXNonceSize {
		t.Fatalf("nonce size = %d, want %d", len(nonce), EAXNonceSize)
	}
	if len(tag) != EAXTagSize {
		t.Fatalf("tag size = %d, want %d", len(tag), EAXTagSize)
	}
	if len(ciphertext) == 0 {
		t.Fatal("ciphertext is empty")
	}
}

func TestAzureKV_GetDecryptDecoding(t *testing.T) {
	provider := newTestProvider(t)
	ctx := context.Background()

	decoding, err := provider.GetDecryptDecoding(ctx, "any-tenant")
	if err != nil {
		t.Fatalf("GetDecryptDecoding: %v", err)
	}

	// Should return the provider itself
	p, ok := decoding.(*AzureKeyVaultKeyProvider)
	if !ok {
		t.Fatalf("decoding type = %T, want *AzureKeyVaultKeyProvider", decoding)
	}
	if p != provider {
		t.Fatal("decoding is not the same provider instance")
	}
}

func TestAzureKV_DecryptWithDecoding(t *testing.T) {
	provider := newTestProvider(t)
	ctx := context.Background()

	plaintext := "credential-value"
	encrypted, err := provider.Encrypt(ctx, "", plaintext)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	decoding, err := provider.GetDecryptDecoding(ctx, "")
	if err != nil {
		t.Fatalf("GetDecryptDecoding: %v", err)
	}

	decrypted, err := provider.DecryptWithDecoding(encrypted, decoding)
	if err != nil {
		t.Fatalf("DecryptWithDecoding: %v", err)
	}
	if decrypted != plaintext {
		t.Fatalf("got %q, want %q", decrypted, plaintext)
	}
}

func TestAzureKV_DecryptLegacyPlaintext(t *testing.T) {
	provider := newTestProvider(t)

	// A non-base64 legacy plaintext value must be returned as-is without any
	// call to Azure Key Vault (KeyProvider contract).
	pt, err := provider.Decrypt(context.Background(), "", "plain-text-value!!")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pt != "plain-text-value!!" {
		t.Fatalf("expected plaintext passthrough, got %q", pt)
	}
}

func TestAzureKV_DecryptWithDecoding_InvalidType(t *testing.T) {
	provider := newTestProvider(t)

	_, err := provider.DecryptWithDecoding("anything", "not-a-provider")
	if err == nil {
		t.Fatal("expected error for invalid decoding type")
	}
	if !strings.Contains(err.Error(), "must be *AzureKeyVaultKeyProvider") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestAzureKV_ParseEnvelope_Errors(t *testing.T) {
	tests := []struct {
		name    string
		data    []byte
		wantErr string
	}{
		{"no prefix", []byte("INVALID:data"), "missing HYBRID: prefix"},
		{"only prefix", []byte(HybridPrefix), "truncated envelope version"},
		{"bad version", append([]byte(HybridPrefix), 0x99), "unsupported envelope version"},
		{"truncated meta len", append([]byte(HybridPrefix), 0x01), "truncated metadata length"},
		{"truncated meta", append(append([]byte(HybridPrefix), 0x01, 0x00, 0x10), []byte("short")...), "truncated metadata"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, _, _, _, _, err := parseEnvelope(tc.data)
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %q, want containing %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestAssembleParseEnvelope_RoundTrip(t *testing.T) {
	metadata := []byte(`{"key_version":"v1","wrap_alg":"RSA-OAEP-256"}`)
	wrappedKey := make([]byte, 256) // simulate RSA-2048 wrapped key
	_, _ = rand.Read(wrappedKey)
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)
	tag := make([]byte, 16)
	_, _ = rand.Read(tag)
	ciphertext := []byte("encrypted-data-here")

	envelope := assembleEnvelope(metadata, wrappedKey, nonce, tag, ciphertext)

	meta, parsedWrappedKey, parsedNonce, parsedTag, parsedCiphertext, err := parseEnvelope(envelope)
	if err != nil {
		t.Fatalf("parseEnvelope: %v", err)
	}

	if meta.KeyVersion != "v1" {
		t.Fatalf("key_version = %q, want %q", meta.KeyVersion, "v1")
	}
	if meta.WrapAlg != "RSA-OAEP-256" {
		t.Fatalf("wrap_alg = %q, want %q", meta.WrapAlg, "RSA-OAEP-256")
	}
	if string(parsedWrappedKey) != string(wrappedKey) {
		t.Fatal("wrapped key mismatch")
	}
	if string(parsedNonce) != string(nonce) {
		t.Fatal("nonce mismatch")
	}
	if string(parsedTag) != string(tag) {
		t.Fatal("tag mismatch")
	}
	if string(parsedCiphertext) != string(ciphertext) {
		t.Fatal("ciphertext mismatch")
	}
}
