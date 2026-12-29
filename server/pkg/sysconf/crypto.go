package sysconf

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
)

const (
	// AESKeySize is the size of AES key in bytes (32 bytes for AES-256)
	AESKeySize = 32
)

// KeyPair represents an RSA public/private key pair
type KeyPair struct {
	PublicKey  string
	PrivateKey string
}

type EncryptedKey[T any] interface {
	ConfigKey[T]
	KeyPair() KeyPair
}

type encryptedKey[T any] struct {
	key     ConfigKey[T]
	keyPair KeyPair
}

func (k *encryptedKey[T]) Key() string {
	return k.key.Key()
}

func (k *encryptedKey[T]) Default() T {
	return k.key.Default()
}

func (k *encryptedKey[T]) KeyPair() KeyPair {
	return k.keyPair
}

// AsEncryptedKey converts a ConfigKey to an EncryptedKey
// use this in both setter and getter if you want a config key to be stored encrypted
func AsEncryptedKey[T any](key ConfigKey[T], keyPair KeyPair) EncryptedKey[T] {
	return &encryptedKey[T]{
		key:     key,
		keyPair: keyPair,
	}
}

func decryptIfNecessary[T any](value string, configKey ConfigKey[T]) (string, error) {
	if encryptedKey, ok := any(configKey).(EncryptedKey[T]); ok {
		return decrypt(value, encryptedKey.KeyPair())
	}
	return value, nil
}

func encryptIfNecessary[T any](value string, configKey ConfigKey[T]) (string, error) {
	if encryptedKey, ok := any(configKey).(EncryptedKey[T]); ok {
		return encrypt(value, encryptedKey.KeyPair())
	}
	return value, nil
}

// EncryptWithKeyPair / DecryptWithKeyPair are exported wrappers around the
// internal hybrid encrypt/decrypt so callers outside this package can reuse
// the same primitives without going through the EncryptedKey[T] indirection.
func EncryptWithKeyPair(plaintext string, keyPair KeyPair) (string, error) {
	return encrypt(plaintext, keyPair)
}

func DecryptWithKeyPair(ciphertext string, keyPair KeyPair) (string, error) {
	return decrypt(ciphertext, keyPair)
}

// encrypt with RSA + AES-256-GCM hybrid encryption and base64 encoding
func encrypt(plaintext string, keyPair KeyPair) (string, error) {
	if plaintext == "" {
		return "", nil
	}

	// Parse public key
	publicKey, err := parseRSAPublicKey(keyPair.PublicKey)
	if err != nil {
		return "", fmt.Errorf("failed to parse public key: %w", err)
	}

	// Generate random AES-256 key
	aesKey := make([]byte, AESKeySize)
	if _, err := io.ReadFull(rand.Reader, aesKey); err != nil {
		return "", fmt.Errorf("failed to generate AES key: %w", err)
	}

	// Encrypt plaintext with AES-256-GCM
	ciphertext, nonce, err := aesGCMEncrypt(aesKey, []byte(plaintext))
	if err != nil {
		return "", fmt.Errorf("failed to encrypt with AES-GCM: %w", err)
	}

	// Encrypt AES key with RSA-OAEP (using SHA-256)
	encryptedAESKey, err := rsa.EncryptOAEP(
		sha256.New(),
		rand.Reader,
		publicKey,
		aesKey,
		nil,
	)
	if err != nil {
		return "", fmt.Errorf("failed to encrypt AES key with RSA: %w", err)
	}

	// Combine: encrypted_aes_key_length (4 bytes) + encrypted_aes_key + nonce + ciphertext
	result := make([]byte, 0, 4+len(encryptedAESKey)+len(nonce)+len(ciphertext))

	// Write the length of encrypted AES key (4 bytes, big-endian)
	keyLength := uint32(len(encryptedAESKey))
	result = append(result, byte(keyLength>>24), byte(keyLength>>16), byte(keyLength>>8), byte(keyLength))

	// Append encrypted AES key, nonce, and ciphertext
	result = append(result, encryptedAESKey...)
	result = append(result, nonce...)
	result = append(result, ciphertext...)

	// Base64 encode the result
	return base64.StdEncoding.EncodeToString(result), nil
}

// decrypt with RSA + AES-256-GCM hybrid decryption and base64 encoding
func decrypt(ciphertext string, keyPair KeyPair) (string, error) {
	if ciphertext == "" {
		return "", nil
	}

	// Base64 decode the ciphertext
	data, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", fmt.Errorf("failed to decode base64: %w", err)
	}

	// Check minimum length (4 bytes for key length + at least some data)
	if len(data) < 4 {
		return "", errors.New("ciphertext too short")
	}

	// Parse private key
	privateKey, err := parseRSAPrivateKey(keyPair.PrivateKey)
	if err != nil {
		return "", fmt.Errorf("failed to parse private key: %w", err)
	}

	// Read the length of encrypted AES key (first 4 bytes, big-endian)
	keyLength := uint32(data[0])<<24 | uint32(data[1])<<16 | uint32(data[2])<<8 | uint32(data[3])

	// Validate key length
	if len(data) < int(4+keyLength) {
		return "", errors.New("invalid encrypted data format")
	}

	// Extract encrypted AES key
	encryptedAESKey := data[4 : 4+keyLength]

	// Decrypt AES key with RSA-OAEP (using SHA-256)
	aesKey, err := rsa.DecryptOAEP(
		sha256.New(),
		rand.Reader,
		privateKey,
		encryptedAESKey,
		nil,
	)
	if err != nil {
		return "", fmt.Errorf("failed to decrypt AES key with RSA: %w", err)
	}

	// Extract nonce and encrypted data
	remaining := data[4+keyLength:]
	if len(remaining) < 12 {
		return "", errors.New("invalid encrypted data: missing nonce")
	}

	nonce := remaining[:12] // GCM standard nonce size is 12 bytes
	encryptedData := remaining[12:]

	// Decrypt with AES-256-GCM
	plaintext, err := aesGCMDecrypt(aesKey, nonce, encryptedData)
	if err != nil {
		return "", fmt.Errorf("failed to decrypt with AES-GCM: %w", err)
	}

	return string(plaintext), nil
}

// aesGCMEncrypt performs AES-256-GCM encryption
func aesGCMEncrypt(key, plaintext []byte) (ciphertext, nonce []byte, err error) {
	// Create AES cipher
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create AES cipher: %w", err)
	}

	// Create GCM mode
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create GCM: %w", err)
	}

	// Generate random nonce
	nonce = make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, fmt.Errorf("failed to generate nonce: %w", err)
	}

	// Encrypt and authenticate
	ciphertext = gcm.Seal(nil, nonce, plaintext, nil)

	return ciphertext, nonce, nil
}

// aesGCMDecrypt performs AES-256-GCM decryption
func aesGCMDecrypt(key, nonce, ciphertext []byte) ([]byte, error) {
	// Create AES cipher
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("failed to create AES cipher: %w", err)
	}

	// Create GCM mode
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("failed to create GCM: %w", err)
	}

	// Decrypt and verify
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to decrypt: %w", err)
	}

	return plaintext, nil
}

// parseRSAPublicKey parses a PEM-encoded RSA public key
func parseRSAPublicKey(pemData string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(pemData))
	if block == nil {
		return nil, errors.New("failed to decode PEM block")
	}

	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("failed to parse public key: %w", err)
	}

	rsaPub, ok := pub.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("not an RSA public key")
	}

	return rsaPub, nil
}

// parseRSAPrivateKey parses a PEM-encoded RSA private key
func parseRSAPrivateKey(pemData string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemData))
	if block == nil {
		return nil, errors.New("failed to decode PEM block")
	}

	priv, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		// Try PKCS8 format
		privInterface, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("failed to parse private key: %w", err)
		}

		rsaPriv, ok := privInterface.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("not an RSA private key")
		}
		return rsaPriv, nil
	}

	return priv, nil
}

// GenerateKeyPair generates a new RSA key pair
func GenerateKeyPair() (KeyPair, error) {
	// Generate 2048-bit RSA key pair
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return KeyPair{}, fmt.Errorf("failed to generate RSA key pair: %w", err)
	}

	// Export public key to PEM format
	publicKeyBytes, err := x509.MarshalPKIXPublicKey(&privateKey.PublicKey)
	if err != nil {
		return KeyPair{}, fmt.Errorf("failed to marshal public key: %w", err)
	}

	publicKeyPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "PUBLIC KEY",
		Bytes: publicKeyBytes,
	})

	// Export private key to PEM format
	privateKeyBytes := x509.MarshalPKCS1PrivateKey(privateKey)
	privateKeyPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: privateKeyBytes,
	})

	return KeyPair{
		PublicKey:  string(publicKeyPEM),
		PrivateKey: string(privateKeyPEM),
	}, nil
}
