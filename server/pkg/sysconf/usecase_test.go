package sysconf

import (
	"encoding/base64"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/assert"
)

var initValues = map[string]string{
	"BRANDING_INFO":   `{"Enabled":true,"ApplicationTitle":"Nvidia","LoginPageLogo":"logo"}`,
	"MFA_ENABLED":     "true",
	"PASSWORD_POLICY": "==",
}

func initRepo(t *testing.T) SysConfigRepo {
	client, err := data.NewEnterpriseClientWithMigrateForTest(
		testdb.NewTestDataSource(),
	)
	if err != nil {
		t.Fatal(err)
	}
	client.SystemSettings.Delete().Exec(t.Context())
	repo := NewSysConfigRepo(client)

	return repo
}

func initData(t *testing.T, repo SysConfigRepo) {
	for k, v := range initValues {
		repo.SetValue(t.Context(), k, v, uuid.Nil.String())
	}
}

func TestGet(t *testing.T) {
	repo := initRepo(t)
	initData(t, repo)
	brandingInfo, err := Get(t.Context(), repo, BRANDING_INFO)
	assert.NoError(t, err)
	assert.Equal(t, "Nvidia", brandingInfo.ApplicationTitle)

	mfaEnabled, err := Get(t.Context(), repo, MFA_ENABLED)
	assert.True(t, *mfaEnabled)
}

func TestGetDefault(t *testing.T) {
	repo := initRepo(t)
	mfaEnabled, err := GetOrDefault(t.Context(), repo, MFA_ENABLED)
	assert.NoError(t, err)
	assert.False(t, *mfaEnabled)

	loginSettings, err := GetOrDefault(t.Context(), repo, LOGIN_TYPES_SETTINGS)
	assert.NoError(t, err)
	assert.Equal(t, LoginTypes{
		EnableEmailPasswordLogin: true,
	}, *loginSettings)
}

func TestGetNonExisting(t *testing.T) {
	repo := initRepo(t)
	_, err := Get(t.Context(), repo, BRANDING_INFO)
	assert.True(t, data.IsNotFound(err))
}

func TestSet(t *testing.T) {

	repo := initRepo(t)
	err := Set(t.Context(), repo, BRANDING_INFO, &BrandingInfo{
		Enabled:          true,
		ApplicationTitle: "Nvidia",
		LoginPageLogo:    "logo",
	})
	assert.NoError(t, err)
	brandingInfo, err := Get(t.Context(), repo, BRANDING_INFO)
	assert.Equal(t, "Nvidia", brandingInfo.ApplicationTitle)

	mfaEnabled := true
	err = Set(t.Context(), repo, MFA_ENABLED, &mfaEnabled)
	assert.NoError(t, err)
	mfaEnabledPtr, err := Get(t.Context(), repo, MFA_ENABLED)
	assert.True(t, *mfaEnabledPtr)

	passwordPolicy := "=="
	err = Set(t.Context(), repo, PASSWORD_POLICY, &passwordPolicy)
	assert.NoError(t, err)
	passwordPolicyPtr, err := Get(t.Context(), repo, PASSWORD_POLICY)
	assert.Equal(t, "==", *passwordPolicyPtr)

}

func TestUniqueKey(t *testing.T) {
	repo := initRepo(t)
	// start two goroutines to set the same key concurrently
	// in two different transactions
	// the second transaction should fail
	wg := sync.WaitGroup{}
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 10 {
			err := Set(t.Context(), repo, BRANDING_INFO, &BrandingInfo{
				Enabled:          true,
				ApplicationTitle: "Nvidia",
				LoginPageLogo:    "value1",
			})
			assert.NoError(t, err)
		}
	}()
	go func() {
		defer wg.Done()
		for range 10 {
			err := Set(t.Context(), repo, BRANDING_INFO, &BrandingInfo{
				Enabled:          true,
				ApplicationTitle: "Apple",
				LoginPageLogo:    "value2",
			})
			assert.NoError(t, err)
		}
	}()
	wg.Wait()
	isUnique, err := repo.IsUniqueForTest(t.Context(), BRANDING_INFO.Key())
	assert.NoError(t, err)
	assert.True(t, isUnique)
}

func TestGenerateKeyPair(t *testing.T) {
	// Test key pair generation
	keyPair, err := GenerateKeyPair()
	assert.NoError(t, err)
	assert.NotEmpty(t, keyPair.PublicKey)
	assert.NotEmpty(t, keyPair.PrivateKey)
	assert.Contains(t, keyPair.PublicKey, "BEGIN PUBLIC KEY")
	assert.Contains(t, keyPair.PrivateKey, "BEGIN RSA PRIVATE KEY")
}

func TestEncryptDecrypt(t *testing.T) {
	// Generate a key pair for testing
	keyPair, err := GenerateKeyPair()
	assert.NoError(t, err)

	plaintext := "sensitive data"

	// Test encryption
	encrypted, err := encrypt(plaintext, keyPair)
	assert.NoError(t, err)
	assert.NotEmpty(t, encrypted)
	assert.NotEqual(t, plaintext, encrypted)

	// Test decryption
	decrypted, err := decrypt(encrypted, keyPair)
	assert.NoError(t, err)
	assert.Equal(t, plaintext, decrypted)

	// Test with empty string
	encrypted, err = encrypt("", keyPair)
	assert.NoError(t, err)
	assert.Equal(t, "", encrypted)
	decrypted, err = decrypt("", keyPair)
	assert.NoError(t, err)
	assert.Equal(t, "", decrypted)

	// Test with long text
	longText := "This is a very long text that needs to be encrypted and decrypted properly. It contains multiple sentences and should work fine with RSA + AES-GCM hybrid encryption."
	encrypted, err = encrypt(longText, keyPair)
	assert.NoError(t, err)
	decrypted, err = decrypt(encrypted, keyPair)
	assert.NoError(t, err)
	assert.Equal(t, longText, decrypted)

	// Test with JSON data
	jsonData := `{"username":"admin","password":"secret123","api_key":"sk-1234567890"}`
	encrypted, err = encrypt(jsonData, keyPair)
	assert.NoError(t, err)
	decrypted, err = decrypt(encrypted, keyPair)
	assert.NoError(t, err)
	assert.Equal(t, jsonData, decrypted)
}

func TestEncryptDecryptWithWrongKey(t *testing.T) {
	keyPair1, err := GenerateKeyPair()
	assert.NoError(t, err)

	keyPair2, err := GenerateKeyPair()
	assert.NoError(t, err)

	plaintext := "sensitive data"

	// Encrypt with keyPair1
	encrypted, err := encrypt(plaintext, keyPair1)
	assert.NoError(t, err)

	// Try to decrypt with keyPair2 (should fail)
	_, err = decrypt(encrypted, keyPair2)
	assert.Error(t, err)
}

func TestDecryptInvalidData(t *testing.T) {
	keyPair, err := GenerateKeyPair()
	assert.NoError(t, err)

	// Test with invalid base64
	_, err = decrypt("not-valid-base64!@#", keyPair)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "decode base64")

	// Test with too short ciphertext (less than 4 bytes)
	_, err = decrypt(encodeBase64([]byte{0, 1}), keyPair)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "too short")

	// Test with malformed data (valid length header but invalid encrypted data)
	_, err = decrypt(encodeBase64([]byte{0, 0, 0, 100}), keyPair) // Invalid key length
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid encrypted data")
}

func TestEncryptedKeySetAndGet(t *testing.T) {
	repo := initRepo(t)

	// Generate a key pair for encryption
	keyPair, err := GenerateKeyPair()
	assert.NoError(t, err)

	// Create an encrypted key for password policy
	encryptedPasswordKey := AsEncryptedKey(PASSWORD_POLICY, keyPair)

	// Set a value with encryption
	passwordPolicy := "StrongPassword123!"
	err = Set(t.Context(), repo, encryptedPasswordKey, &passwordPolicy)
	assert.NoError(t, err)

	// Get the raw value from database (should be encrypted)
	rawValue, err := repo.FindByKey(t.Context(), encryptedPasswordKey.Key())
	assert.NoError(t, err)
	// The raw value should NOT be the plaintext
	assert.NotEqual(t, passwordPolicy, rawValue)
	// The raw value should be base64 encoded
	_, err = base64.StdEncoding.DecodeString(rawValue)
	assert.NoError(t, err, "Raw value should be valid base64")

	// Get the value with decryption
	retrievedPolicy, err := Get(t.Context(), repo, encryptedPasswordKey)
	assert.NoError(t, err)
	assert.Equal(t, passwordPolicy, *retrievedPolicy)
}

func TestEncryptedKeyWithComplexType(t *testing.T) {
	repo := initRepo(t)

	// Generate a key pair for encryption
	keyPair, err := GenerateKeyPair()
	assert.NoError(t, err)

	// Create an encrypted key for branding info
	encryptedBrandingKey := AsEncryptedKey(BRANDING_INFO, keyPair)

	// Set a complex struct with encryption
	brandingInfo := BrandingInfo{
		Enabled:          true,
		ApplicationTitle: "SecureApp",
		LoginPageLogo:    "secure-logo.png",
	}
	err = Set(t.Context(), repo, encryptedBrandingKey, &brandingInfo)
	assert.NoError(t, err)

	// Get the raw value from database (should be encrypted JSON)
	rawValue, err := repo.FindByKey(t.Context(), encryptedBrandingKey.Key())
	assert.NoError(t, err)
	// The raw value should NOT contain the plaintext title
	assert.NotContains(t, rawValue, "SecureApp")
	// The raw value should be base64 encoded
	_, err = base64.StdEncoding.DecodeString(rawValue)
	assert.NoError(t, err, "Raw value should be valid base64")

	// Get the value with decryption
	retrievedInfo, err := Get(t.Context(), repo, encryptedBrandingKey)
	assert.NoError(t, err)
	assert.Equal(t, brandingInfo.ApplicationTitle, retrievedInfo.ApplicationTitle)
	assert.Equal(t, brandingInfo.LoginPageLogo, retrievedInfo.LoginPageLogo)
	assert.Equal(t, brandingInfo.Enabled, retrievedInfo.Enabled)
}

func TestEncryptedKeyGetOrDefault(t *testing.T) {
	repo := initRepo(t)

	// Generate a key pair for encryption
	keyPair, err := GenerateKeyPair()
	assert.NoError(t, err)

	// Create an encrypted key for MFA_ENABLED
	encryptedMfaKey := AsEncryptedKey(MFA_ENABLED, keyPair)

	// Get a non-existing encrypted value (should return default)
	mfaEnabled, err := GetOrDefault(t.Context(), repo, encryptedMfaKey)
	assert.NoError(t, err)
	assert.False(t, *mfaEnabled) // Default value is false

	// Set a value
	trueValue := true
	err = Set(t.Context(), repo, encryptedMfaKey, &trueValue)
	assert.NoError(t, err)

	// Get the encrypted value
	retrievedValue, err := GetOrDefault(t.Context(), repo, encryptedMfaKey)
	assert.NoError(t, err)
	assert.True(t, *retrievedValue)
}

func TestEncryptedKeyWithWrongDecryptionKey(t *testing.T) {
	repo := initRepo(t)

	// Generate two different key pairs
	keyPair1, err := GenerateKeyPair()
	assert.NoError(t, err)

	keyPair2, err := GenerateKeyPair()
	assert.NoError(t, err)

	// Create an encrypted key with keyPair1
	encryptedKey1 := AsEncryptedKey(PASSWORD_POLICY, keyPair1)

	// Set a value with keyPair1
	password := "MySecurePassword"
	err = Set(t.Context(), repo, encryptedKey1, &password)
	assert.NoError(t, err)

	// Try to get with different key (keyPair2) - should fail
	encryptedKey2 := AsEncryptedKey(PASSWORD_POLICY, keyPair2)
	_, err = Get(t.Context(), repo, encryptedKey2)
	assert.Error(t, err)
}

func TestEncryptDecryptMultipleValues(t *testing.T) {
	repo := initRepo(t)

	// Generate a key pair for encryption
	keyPair, err := GenerateKeyPair()
	assert.NoError(t, err)

	// Create encrypted keys for different config values
	encryptedPasswordKey := AsEncryptedKey(PASSWORD_POLICY, keyPair)

	// Set multiple values with valid UUIDs
	password1 := "Password123!"
	user1ID := uuid.New().String()
	err = SetWithUserId(t.Context(), repo, encryptedPasswordKey, &password1, user1ID)
	assert.NoError(t, err)

	password2 := "AnotherPassword456@"
	user2ID := uuid.New().String()
	err = SetWithUserId(t.Context(), repo, encryptedPasswordKey, &password2, user2ID)
	assert.NoError(t, err)

	// Get the last value
	retrievedPassword, err := Get(t.Context(), repo, encryptedPasswordKey)
	assert.NoError(t, err)
	assert.Equal(t, password2, *retrievedPassword)
}

func TestEncryptDecryptWithSpecialCharacters(t *testing.T) {
	keyPair, err := GenerateKeyPair()
	assert.NoError(t, err)

	// Test with various special characters
	testCases := []string{
		"Hello, 世界!",
		"Emoji: 😀🎉🔐",
		"Special chars: !@#$%^&*()_+-=[]{}|;:',.<>?/~`",
		"Newlines\nand\ttabs",
		`JSON: {"key": "value", "nested": {"array": [1,2,3]}}`,
	}

	for _, testCase := range testCases {
		encrypted, err := encrypt(testCase, keyPair)
		assert.NoError(t, err)

		decrypted, err := decrypt(encrypted, keyPair)
		assert.NoError(t, err)
		assert.Equal(t, testCase, decrypted, "Failed for: %s", testCase)
	}
}

func TestOtelExporterEndpointEncryption(t *testing.T) {
	repo := initRepo(t)

	// Step 1: Generate and store a global tenant key pair
	keyPair, err := GenerateKeyPair()
	assert.NoError(t, err)

	globalKeyPair := GlobalTenantKeyPair{
		PublicKey:  keyPair.PublicKey,
		PrivateKey: keyPair.PrivateKey,
	}
	err = Set(t.Context(), repo, GLOBAL_TENANT_KEY_PAIR, &globalKeyPair)
	assert.NoError(t, err)

	// Step 2: Create an OtelConfig with sensitive data
	otelConfig := OtelConfig{
		Mode: EndpointModeDedicated,
		MetricsEndpoint: OtelExporterEndpoint{
			Enabled:     true,
			Endpoint:    "https://metrics.example.com:4317",
			Compression: CompressionGzip,
			Protocol:    ExporterProtocolGrpc,
			Timeout:     30 * time.Second,
			Headers: map[string]string{
				"Authorization": "Bearer secret-token-12345",
				"X-API-Key":     "super-secret-api-key",
			},
			TLS: OtelExporterTlsConfig{
				CAPem:              "-----BEGIN CERTIFICATE-----\nCA_CERT_DATA\n-----END CERTIFICATE-----",
				Insecure:           false,
				ClientCertPem:      "-----BEGIN CERTIFICATE-----\nCLIENT_CERT\n-----END CERTIFICATE-----",
				ClientKeyPem:       "-----BEGIN PRIVATE KEY-----\nPRIVATE_KEY_DATA\n-----END PRIVATE KEY-----",
				InsecureSkipVerify: false,
			},
		},
		TracesEndpoint: OtelExporterEndpoint{
			Enabled:     true,
			Endpoint:    "https://traces.example.com:4318",
			Compression: CompressionGzip,
			Protocol:    ExporterProtocolHttpProtobuf,
			Timeout:     20 * time.Second,
			Headers: map[string]string{
				"Authorization": "Bearer another-secret-token",
			},
			TLS: OtelExporterTlsConfig{
				Insecure: true,
			},
		},
	}

	// Step 3: Store the config using the encrypted wrapper function
	err = SetOtelExporterEndpoint(t.Context(), repo, &otelConfig)
	assert.NoError(t, err)

	// Step 4: Get the raw value from database (should be encrypted)
	rawValue, err := repo.FindByKey(t.Context(), OTEL_EXPORTER_ENDPOINT.Key())
	assert.NoError(t, err)

	// The raw value should be base64 encoded (encrypted)
	_, err = base64.StdEncoding.DecodeString(rawValue)
	assert.NoError(t, err, "Raw value should be valid base64")

	// The raw value should NOT contain any sensitive plaintext data
	assert.NotContains(t, rawValue, "secret-token-12345", "Raw value should not contain plaintext token")
	assert.NotContains(t, rawValue, "super-secret-api-key", "Raw value should not contain plaintext API key")
	assert.NotContains(t, rawValue, "metrics.example.com", "Raw value should not contain plaintext endpoint")
	assert.NotContains(t, rawValue, "traces.example.com", "Raw value should not contain plaintext endpoint")
	assert.NotContains(t, rawValue, "PRIVATE_KEY_DATA", "Raw value should not contain plaintext private key")

	// Step 5: Retrieve the config using the encrypted wrapper function
	retrievedConfig, err := GetOrDefaultOtelExporterEndpoint(t.Context(), repo)
	assert.NoError(t, err)

	// Step 6: Verify all fields are correctly decrypted
	assert.Equal(t, string(EndpointModeDedicated), string(retrievedConfig.Mode))

	// Verify metrics endpoint
	assert.True(t, retrievedConfig.MetricsEndpoint.Enabled)
	assert.Equal(t, "https://metrics.example.com:4317", retrievedConfig.MetricsEndpoint.Endpoint)
	assert.Equal(t, CompressionGzip, retrievedConfig.MetricsEndpoint.Compression)
	assert.Equal(t, ExporterProtocolGrpc, retrievedConfig.MetricsEndpoint.Protocol)
	assert.Equal(t, 30*time.Second, retrievedConfig.MetricsEndpoint.Timeout)
	assert.Equal(t, "Bearer secret-token-12345", retrievedConfig.MetricsEndpoint.Headers["Authorization"])
	assert.Equal(t, "super-secret-api-key", retrievedConfig.MetricsEndpoint.Headers["X-API-Key"])
	assert.Equal(t, "-----BEGIN CERTIFICATE-----\nCA_CERT_DATA\n-----END CERTIFICATE-----", retrievedConfig.MetricsEndpoint.TLS.CAPem)
	assert.Equal(t, "-----BEGIN CERTIFICATE-----\nCLIENT_CERT\n-----END CERTIFICATE-----", retrievedConfig.MetricsEndpoint.TLS.ClientCertPem)
	assert.Equal(t, "-----BEGIN PRIVATE KEY-----\nPRIVATE_KEY_DATA\n-----END PRIVATE KEY-----", retrievedConfig.MetricsEndpoint.TLS.ClientKeyPem)
	assert.False(t, retrievedConfig.MetricsEndpoint.TLS.Insecure)
	assert.False(t, retrievedConfig.MetricsEndpoint.TLS.InsecureSkipVerify)

	// Verify traces endpoint
	assert.True(t, retrievedConfig.TracesEndpoint.Enabled)
	assert.Equal(t, "https://traces.example.com:4318", retrievedConfig.TracesEndpoint.Endpoint)
	assert.Equal(t, CompressionGzip, retrievedConfig.TracesEndpoint.Compression)
	assert.Equal(t, ExporterProtocolHttpProtobuf, retrievedConfig.TracesEndpoint.Protocol)
	assert.Equal(t, 20*time.Second, retrievedConfig.TracesEndpoint.Timeout)
	assert.Equal(t, "Bearer another-secret-token", retrievedConfig.TracesEndpoint.Headers["Authorization"])
	assert.True(t, retrievedConfig.TracesEndpoint.TLS.Insecure)
}

func TestOtelExporterEndpointWithoutKeyPair(t *testing.T) {
	repo := initRepo(t)

	// Don't create a GLOBAL_TENANT_KEY_PAIR - test fallback behavior

	// Create an OtelConfig
	otelConfig := OtelConfig{
		Mode: EndpointModeUnified,
		MetricsEndpoint: OtelExporterEndpoint{
			Enabled:  true,
			Endpoint: "https://otel.example.com",
			Protocol: ExporterProtocolGrpc,
			Timeout:  10 * time.Second,
		},
		TracesEndpoint: OtelExporterEndpoint{
			Enabled:  true,
			Endpoint: "https://otel.example.com",
			Protocol: ExporterProtocolGrpc,
			Timeout:  10 * time.Second,
		},
		// Post-ENG-1581 unified rows carry all three signals; a unified row
		// without logs_endpoint is treated as legacy and migrated to dedicated.
		LogsEndpoint: OtelExporterEndpoint{
			Enabled:  true,
			Endpoint: "https://otel.example.com",
			Protocol: ExporterProtocolGrpc,
			Timeout:  10 * time.Second,
		},
	}

	// Should store without encryption when key pair doesn't exist
	err := SetOtelExporterEndpoint(t.Context(), repo, &otelConfig)
	assert.NoError(t, err)

	// Should retrieve successfully (without decryption)
	retrievedConfig, err := GetOrDefaultOtelExporterEndpoint(t.Context(), repo)
	assert.NoError(t, err)
	assert.Equal(t, string(EndpointModeUnified), string(retrievedConfig.Mode))
	assert.Equal(t, "https://otel.example.com", retrievedConfig.MetricsEndpoint.Endpoint)
}

func TestOtelExporterEndpointUpdateWithEncryption(t *testing.T) {
	repo := initRepo(t)

	// Create global tenant key pair
	keyPair, err := GenerateKeyPair()
	assert.NoError(t, err)

	globalKeyPair := GlobalTenantKeyPair{
		PublicKey:  keyPair.PublicKey,
		PrivateKey: keyPair.PrivateKey,
	}
	err = Set(t.Context(), repo, GLOBAL_TENANT_KEY_PAIR, &globalKeyPair)
	assert.NoError(t, err)

	// Set initial config
	initialConfig := OtelConfig{
		Mode: EndpointModeUnified,
		MetricsEndpoint: OtelExporterEndpoint{
			Enabled:  true,
			Endpoint: "https://initial.example.com",
			Headers: map[string]string{
				"X-Initial": "initial-secret",
			},
		},
		TracesEndpoint: OtelExporterEndpoint{
			Enabled:  true,
			Endpoint: "https://initial.example.com",
		},
	}
	err = SetOtelExporterEndpoint(t.Context(), repo, &initialConfig)
	assert.NoError(t, err)

	// Update the config
	updatedConfig := OtelConfig{
		Mode: EndpointModeDedicated,
		MetricsEndpoint: OtelExporterEndpoint{
			Enabled:  true,
			Endpoint: "https://updated-metrics.example.com",
			Headers: map[string]string{
				"X-Updated": "updated-secret",
			},
		},
		TracesEndpoint: OtelExporterEndpoint{
			Enabled:  true,
			Endpoint: "https://updated-traces.example.com",
			Headers: map[string]string{
				"X-Trace-Secret": "trace-secret-key",
			},
		},
	}
	err = SetOtelExporterEndpoint(t.Context(), repo, &updatedConfig)
	assert.NoError(t, err)

	// Verify the raw value is still encrypted
	rawValue, err := repo.FindByKey(t.Context(), OTEL_EXPORTER_ENDPOINT.Key())
	assert.NoError(t, err)
	assert.NotContains(t, rawValue, "updated-secret", "Updated config should be encrypted")
	assert.NotContains(t, rawValue, "trace-secret-key", "Updated config should be encrypted")
	assert.NotContains(t, rawValue, "updated-metrics.example.com", "Updated config should be encrypted")

	// Retrieve and verify
	retrievedConfig, err := GetOrDefaultOtelExporterEndpoint(t.Context(), repo)
	assert.NoError(t, err)
	assert.Equal(t, string(EndpointModeDedicated), string(retrievedConfig.Mode))
	assert.Equal(t, "https://updated-metrics.example.com", retrievedConfig.MetricsEndpoint.Endpoint)
	assert.Equal(t, "updated-secret", retrievedConfig.MetricsEndpoint.Headers["X-Updated"])
	assert.Equal(t, "https://updated-traces.example.com", retrievedConfig.TracesEndpoint.Endpoint)
	assert.Equal(t, "trace-secret-key", retrievedConfig.TracesEndpoint.Headers["X-Trace-Secret"])
}

// Helper function for testing
func encodeBase64(data []byte) string {
	return base64.StdEncoding.EncodeToString(data)
}
