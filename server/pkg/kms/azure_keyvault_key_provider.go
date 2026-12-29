package kms

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/security/keyvault/azkeys"
)

// Envelope format constants (compatible with community Python implementation).
const (
	envelopeVersion      = 1
	defaultWrapAlgorithm = "RSA-OAEP-256"
	defaultAzureKeySize  = 2048

	// defaultGlobalKeyName is used when no explicit key name is provided.
	// This is the key name for the enterprise global credential encryption key.
	defaultGlobalKeyName = "dify-enterprise-global"

	// tenantKeyNameFormat derives the per-tenant Azure KV key name from a tenant
	// ID. Must align with Dify CE implementation.
	tenantKeyNameFormat = "dify-tenant-%s"
)

// envelopeMetadata is serialized as JSON inside the ciphertext envelope.
type envelopeMetadata struct {
	KeyVersion string `json:"key_version"`
	WrapAlg    string `json:"wrap_alg"`
}

// AzureKeyVaultKeyProvider implements KeyProvider using Azure Key Vault
// envelope encryption. The DEK (AES-128) is wrapped by an RSA key managed
// entirely within Azure Key Vault; the RSA private key never leaves the vault.
//
// In the "global" role, a single fixed key (keyName) is used for all
// encrypt/decrypt operations regardless of the tenantID parameter—mirroring
// how GlobalTenantKeySource uses one RSA key pair for all enterprise credentials.
//
// Ciphertext envelope layout (see docs/credential-kms-design.md § 2.5.2):
//
//	HYBRID: (7 bytes)
//	+ envelope_version (1 byte)
//	+ metadata_len (2 bytes BE) + metadata (JSON)
//	+ wrapped_key_len (2 bytes BE) + wrapped_key
//	+ nonce (16 bytes) + tag (16 bytes) + ciphertext
type AzureKeyVaultKeyProvider struct {
	client *azkeys.Client
	// fixed Azure KV key name (used when keyNameResolver is nil)
	// used as a global key
	keyName string
	keySize int32
	logger  *slog.Logger

	// keyNameResolver, when set, resolves the Azure KV key name per tenant.
	// This is used in the workspace role: the community instance stores each
	// tenant's KV key reference (e.g. "dify-tenant-<tenant_id>") in the
	// tenant's encrypt_public_key column, and credential sync must wrap with
	// that per-tenant key so the community can unwrap it. When nil, the
	// provider operates in the global role using the fixed keyName and ignores
	// tenantID.
	keyNameResolver func(ctx context.Context, tenantID string) (string, error)
}

// resolveKeyName returns the Azure KV key name to use for the given tenant.
// In the global role (keyNameResolver == nil) the fixed keyName is returned and
// tenantID is ignored; in the workspace role the resolver maps tenantID to the
// community-managed per-tenant key reference.
func (p *AzureKeyVaultKeyProvider) resolveKeyName(ctx context.Context, tenantID string) (string, error) {
	if p.keyNameResolver != nil {
		return p.keyNameResolver(ctx, tenantID)
	}
	return p.keyName, nil
}

// azureTenantDecoding is the opaque decoding context returned by
// GetDecryptDecoding when the provider operates in the per-tenant workspace
// role. It carries the pre-resolved key name so DecryptWithDecoding (which has
// no context/tenantID) can unwrap without re-resolving.
type azureTenantDecoding struct {
	provider *AzureKeyVaultKeyProvider
	keyName  string
}

// NewAzureKeyVaultKeyProvider creates a new Azure Key Vault key provider and
// ensures the encryption key exists in the vault (auto-provisions on first run).
func NewAzureKeyVaultKeyProvider(vaultURL string, keySize int32, logger *slog.Logger) (*AzureKeyVaultKeyProvider, error) {
	cred, err := azidentity.NewDefaultAzureCredential(nil)
	if err != nil {
		return nil, fmt.Errorf("azure default credential: %w", err)
	}

	client, err := azkeys.NewClient(vaultURL, cred, nil)
	if err != nil {
		return nil, fmt.Errorf("azure keyvault client: %w", err)
	}

	if keySize <= 0 {
		keySize = defaultAzureKeySize
	}

	p := &AzureKeyVaultKeyProvider{
		client:  client,
		keyName: defaultGlobalKeyName,
		keySize: keySize,
		logger:  logger,
	}

	// Auto-provision key at startup (like GlobalTenantKeySource.initGlobalTenantKeyPair)
	if err := p.ensureKeyExists(context.Background()); err != nil {
		return nil, fmt.Errorf("azure keyvault ensure key exists: %w", err)
	}

	return p, nil
}

// NewAzureKeyVaultWorkspaceProvider creates an Azure Key Vault provider for the
// workspace role. Unlike the global provider it does NOT provision any key: the
// keys are owned by the community instance. The per-tenant key name is derived
// from the tenant ID (tenantKeyNameFormat) — this is the Azure provider's own
// tenant->key mapping and matches the reference the community stores in
// encrypt_public_key, so no database lookup is required.
func NewAzureKeyVaultWorkspaceProvider(vaultURL string, keySize int32, logger *slog.Logger) (*AzureKeyVaultKeyProvider, error) {
	cred, err := azidentity.NewDefaultAzureCredential(nil)
	if err != nil {
		return nil, fmt.Errorf("azure default credential: %w", err)
	}

	client, err := azkeys.NewClient(vaultURL, cred, nil)
	if err != nil {
		return nil, fmt.Errorf("azure keyvault client: %w", err)
	}

	if keySize <= 0 {
		keySize = defaultAzureKeySize
	}

	return &AzureKeyVaultKeyProvider{
		client:          client,
		keySize:         keySize,
		logger:          logger,
		keyNameResolver: tenantKeyName,
	}, nil
}

// tenantKeyName derives the Azure KV key name for a tenant. It is the Azure
// provider's tenant->key mapping (see tenantKeyNameFormat).
func tenantKeyName(_ context.Context, tenantID string) (string, error) {
	if tenantID == "" {
		return "", fmt.Errorf("azure keyvault: empty tenant ID for per-tenant key")
	}
	return fmt.Sprintf(tenantKeyNameFormat, tenantID), nil
}

// newAzureKeyVaultKeyProviderWithClient creates a provider with an injected
// client (for testing). Does NOT call ensureKeyExists—tests provision explicitly.
func newAzureKeyVaultKeyProviderWithClient(client *azkeys.Client, keyName string, keySize int32, logger *slog.Logger) *AzureKeyVaultKeyProvider {
	if keySize <= 0 {
		keySize = defaultAzureKeySize
	}
	if keyName == "" {
		keyName = defaultGlobalKeyName
	}
	return &AzureKeyVaultKeyProvider{
		client:  client,
		keyName: keyName,
		keySize: keySize,
		logger:  logger,
	}
}

func isAzureNotFound(err error) bool {
	typedErr, ok := errors.AsType[*azcore.ResponseError](err)
	return ok && typedErr.StatusCode == http.StatusNotFound
}

// ensureKeyExists checks if the key already exists in Azure Key Vault; if not,
// it creates a new RSA key. This is the Azure KV equivalent of
// GlobalTenantKeySource.initGlobalTenantKeyPair().
func (p *AzureKeyVaultKeyProvider) ensureKeyExists(ctx context.Context) error {
	// Try to get the key; if it exists, we're done
	_, err := p.client.GetKey(ctx, p.keyName, "", nil)
	if err == nil {
		p.logger.Info("Azure Key Vault key already exists",
			slog.String("key_name", p.keyName),
		)
		return nil
	}

	if !isAzureNotFound(err) {
		return fmt.Errorf("get key %q: %w", p.keyName, err)
	}

	// Key doesn't exist—create it
	p.logger.Info("provisioning Azure Key Vault key",
		slog.String("key_name", p.keyName),
		slog.Int("key_size", int(p.keySize)),
	)

	params := azkeys.CreateKeyParameters{
		Kty:     to.Ptr(azkeys.KeyTypeRSA),
		KeySize: to.Ptr(p.keySize),
	}

	_, err = p.client.CreateKey(ctx, p.keyName, params, nil)
	if err != nil {
		return fmt.Errorf("create key %q: %w", p.keyName, err)
	}

	return nil
}

// Encrypt performs envelope encryption: generates a random AES-128 DEK,
// encrypts plaintext with AES-EAX, wraps the DEK with Azure Key Vault,
// and assembles the self-describing envelope.
//
// In the global role the tenantID parameter is ignored (fixed keyName); in the
// workspace role it selects the per-tenant key via keyNameResolver.
func (p *AzureKeyVaultKeyProvider) Encrypt(ctx context.Context, tenantID string, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}

	keyName, err := p.resolveKeyName(ctx, tenantID)
	if err != nil {
		return "", err
	}

	// 1. Generate random AES-128 key (DEK)
	aesKey := make([]byte, AESKeySize)
	if _, err := rand.Read(aesKey); err != nil {
		return "", fmt.Errorf("generate AES key: %w", err)
	}

	// 2. Encrypt plaintext with AES-EAX
	ciphertext, nonce, tag, err := aesEAXEncrypt(aesKey, []byte(plaintext))
	if err != nil {
		return "", fmt.Errorf("AES-EAX encrypt: %w", err)
	}

	// 3. Resolve latest key version and wrap the DEK
	version, err := p.latestKeyVersion(ctx, keyName)
	if err != nil {
		return "", fmt.Errorf("resolve key version: %w", err)
	}

	wrapResp, err := p.client.WrapKey(ctx, keyName, version, azkeys.KeyOperationParameters{
		Algorithm: to.Ptr(azkeys.EncryptionAlgorithmRSAOAEP256),
		Value:     aesKey,
	}, nil)
	if err != nil {
		return "", fmt.Errorf("azure keyvault wrap key: %w", err)
	}

	// 4. Build metadata
	meta := envelopeMetadata{
		KeyVersion: version,
		WrapAlg:    defaultWrapAlgorithm,
	}
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return "", fmt.Errorf("marshal metadata: %w", err)
	}

	// 5. Assemble envelope
	envelope := assembleEnvelope(metaBytes, wrapResp.Result, nonce, tag, ciphertext)

	return base64.StdEncoding.EncodeToString(envelope), nil
}

// Decrypt parses the envelope, unwraps the DEK via Azure Key Vault, and
// decrypts the ciphertext. The key version used for unwrap comes from the
// envelope metadata, ensuring old ciphertexts remain decryptable after rotation.
//
// In the global role the tenantID parameter is ignored (fixed keyName); in the
// workspace role it selects the per-tenant key via keyNameResolver.
func (p *AzureKeyVaultKeyProvider) Decrypt(ctx context.Context, tenantID string, ciphertextB64 string) (string, error) {
	if ciphertextB64 == "" {
		return "", nil
	}

	keyName, err := p.resolveKeyName(ctx, tenantID)
	if err != nil {
		return "", err
	}
	return p.decryptWithKeyName(ctx, keyName, ciphertextB64)
}

// decryptWithKeyName unwraps the envelope's DEK with the given Azure KV key and
// decrypts the payload. The key version comes from the envelope metadata so old
// ciphertexts remain decryptable after rotation.
func (p *AzureKeyVaultKeyProvider) decryptWithKeyName(ctx context.Context, keyName, ciphertextB64 string) (string, error) {
	if ciphertextB64 == "" {
		return "", nil
	}

	if !isBase64Like(ciphertextB64) {
		if p.logger != nil {
			p.logger.Warn("Decrypt: value appears to be plaintext (not base64), using as-is",
				"ciphertext_len", len(ciphertextB64))
		}
		return ciphertextB64, nil
	}

	raw, err := base64.StdEncoding.DecodeString(ciphertextB64)
	if err != nil {
		return "", fmt.Errorf("base64 decode: %w", err)
	}

	meta, wrappedKey, nonce, tag, ciphertext, err := parseEnvelope(raw)
	if err != nil {
		return "", err
	}

	wrapAlg := azkeys.EncryptionAlgorithmRSAOAEP256
	if meta.WrapAlg != "" {
		wrapAlg = azkeys.EncryptionAlgorithm(meta.WrapAlg)
	}

	unwrapResp, err := p.client.UnwrapKey(ctx, keyName, meta.KeyVersion, azkeys.KeyOperationParameters{
		Algorithm: to.Ptr(wrapAlg),
		Value:     wrappedKey,
	}, nil)
	if err != nil {
		return "", fmt.Errorf("azure keyvault unwrap key: %w", err)
	}

	plaintext, err := aesEAXDecrypt(unwrapResp.Result, ciphertext, nonce, tag)
	if err != nil {
		return "", fmt.Errorf("AES-EAX decrypt: %w", err)
	}

	return string(plaintext), nil
}

// GetDecryptDecoding returns a decoding context for batch decryption.
// In the global role there is nothing to pre-load (key lookup happens at unwrap
// time from the envelope's key_version), so the provider itself is returned. In
// the workspace role the per-tenant key name is pre-resolved and carried in an
// azureTenantDecoding, since DecryptWithDecoding has no context/tenantID.
func (p *AzureKeyVaultKeyProvider) GetDecryptDecoding(ctx context.Context, tenantID string) (any, error) {
	if p.keyNameResolver == nil {
		return p, nil
	}
	keyName, err := p.resolveKeyName(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	return &azureTenantDecoding{provider: p, keyName: keyName}, nil
}

// DecryptWithDecoding decrypts using the context returned by GetDecryptDecoding.
func (p *AzureKeyVaultKeyProvider) DecryptWithDecoding(ciphertextB64 string, decoding any) (string, error) {
	switch d := decoding.(type) {
	case *AzureKeyVaultKeyProvider:
		return d.Decrypt(context.Background(), "", ciphertextB64)
	case *azureTenantDecoding:
		return d.provider.decryptWithKeyName(context.Background(), d.keyName, ciphertextB64)
	default:
		return "", fmt.Errorf("azure keyvault: decoding must be *AzureKeyVaultKeyProvider, got %T", decoding)
	}
}

// latestKeyVersion returns the version string of the key's current (latest)
// version. Fetching the key with an empty version returns the latest version,
// so this is a single lookup rather than enumerating every version.
func (p *AzureKeyVaultKeyProvider) latestKeyVersion(ctx context.Context, keyName string) (string, error) {
	resp, err := p.client.GetKey(ctx, keyName, "", nil)
	if err != nil {
		return "", fmt.Errorf("get key %q: %w", keyName, err)
	}
	if resp.Key == nil || resp.Key.KID == nil {
		return "", fmt.Errorf("no key versions found for %q", keyName)
	}
	version := resp.Key.KID.Version()
	if version == "" {
		return "", fmt.Errorf("no key versions found for %q", keyName)
	}
	return version, nil
}

// assembleEnvelope builds the binary envelope (before base64 encoding).
func assembleEnvelope(metadata, wrappedKey, nonce, tag, ciphertext []byte) []byte {
	// Calculate total size
	size := len(HybridPrefix) + 1 + 2 + len(metadata) + 2 + len(wrappedKey) + len(nonce) + len(tag) + len(ciphertext)
	buf := make([]byte, 0, size)

	// PREFIX
	buf = append(buf, HybridPrefix...)
	// envelope_version
	buf = append(buf, byte(envelopeVersion))
	// metadata_len (2 bytes BE) + metadata
	buf = binary.BigEndian.AppendUint16(buf, uint16(len(metadata)))
	buf = append(buf, metadata...)
	// wrapped_key_len (2 bytes BE) + wrapped_key
	buf = binary.BigEndian.AppendUint16(buf, uint16(len(wrappedKey)))
	buf = append(buf, wrappedKey...)
	// nonce + tag + ciphertext
	buf = append(buf, nonce...)
	buf = append(buf, tag...)
	buf = append(buf, ciphertext...)

	return buf
}

// parseEnvelope parses the binary envelope and returns its components.
func parseEnvelope(data []byte) (meta envelopeMetadata, wrappedKey, nonce, tag, ciphertext []byte, err error) {
	prefix := []byte(HybridPrefix)
	if len(data) < len(prefix) || string(data[:len(prefix)]) != HybridPrefix {
		err = fmt.Errorf("azure keyvault: missing HYBRID: prefix")
		return
	}
	body := data[len(prefix):]

	// envelope_version
	if len(body) < 1 {
		err = fmt.Errorf("azure keyvault: truncated envelope version")
		return
	}
	if body[0] != envelopeVersion {
		err = fmt.Errorf("azure keyvault: unsupported envelope version %d", body[0])
		return
	}
	offset := 1

	// metadata_len + metadata
	if len(body) < offset+2 {
		err = fmt.Errorf("azure keyvault: truncated metadata length")
		return
	}
	metaLen := int(binary.BigEndian.Uint16(body[offset : offset+2]))
	offset += 2
	if len(body) < offset+metaLen {
		err = fmt.Errorf("azure keyvault: truncated metadata")
		return
	}
	if jsonErr := json.Unmarshal(body[offset:offset+metaLen], &meta); jsonErr != nil {
		err = fmt.Errorf("azure keyvault: invalid metadata JSON: %w", jsonErr)
		return
	}
	offset += metaLen

	// wrapped_key_len + wrapped_key
	if len(body) < offset+2 {
		err = fmt.Errorf("azure keyvault: truncated wrapped key length")
		return
	}
	keyLen := int(binary.BigEndian.Uint16(body[offset : offset+2]))
	offset += 2
	if len(body) < offset+keyLen+EAXNonceSize+EAXTagSize {
		err = fmt.Errorf("azure keyvault: truncated wrapped key/nonce/tag")
		return
	}
	wrappedKey = body[offset : offset+keyLen]
	offset += keyLen

	// nonce + tag + ciphertext
	nonce = body[offset : offset+EAXNonceSize]
	offset += EAXNonceSize
	tag = body[offset : offset+EAXTagSize]
	offset += EAXTagSize
	ciphertext = body[offset:]

	return
}
