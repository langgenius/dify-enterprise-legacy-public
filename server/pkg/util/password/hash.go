package password

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"

	"golang.org/x/crypto/pbkdf2"
)

const (
	saltLength    = 16
	pbkdf2Iter    = 10000
	pbkdf2KeySize = sha256.Size
)

// HashResult contains password hash artefacts and metrics.
type HashResult struct {
	HashBase64 string
	SaltBase64 string
	Metrics    Metrics
	Ciphertext string // AES-256-GCM encrypted metrics (base64 string)
}

// HashWithPolicy hashes the password, computes metrics and encrypts them with the given key.
func HashWithPolicy(plain string, p Policy, key []byte) (HashResult, error) {
	salt, saltBase64, err := NewSaltBase64()
	if err != nil {
		return HashResult{}, err
	}
	hashed := hashPBKDF2Base64(plain, salt)
	metrics := ComputeMetrics(plain)
	ciphertext, err := EncryptMetrics(metrics, key)
	if err != nil {
		return HashResult{}, err
	}
	return HashResult{
		HashBase64: hashed,
		SaltBase64: saltBase64,
		Metrics:    metrics,
		Ciphertext: ciphertext,
	}, nil
}

// VerifyPassword checks whether the plain password matches the stored hash & salt.
func VerifyPassword(saltBase64, hashBase64, plain string) (bool, error) {
	salt, err := base64.StdEncoding.DecodeString(saltBase64)
	if err != nil {
		return false, err
	}
	if plain == "" {
		return false, errors.New("password: plain password required")
	}
	expected := hashPBKDF2Base64(plain, salt)
	return expected == hashBase64, nil
}

// NewSaltBase64 produces random salt and its base64 encoding.
// Returns an error if the cryptographically secure random number generator fails.
// Callers MUST NOT fall back to insecure alternatives - this indicates a critical system issue.
func NewSaltBase64() ([]byte, string, error) {
	salt := make([]byte, saltLength)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, "", errors.New("password: CRITICAL SECURITY ERROR - failed to generate cryptographically secure random salt")
	}
	return salt, base64.StdEncoding.EncodeToString(salt), nil
}

// HashPBKDF2 re-exposes hashing using base64 encoded salt.
func HashPBKDF2(plain string, saltBase64 string) (string, error) {
	salt, err := base64.StdEncoding.DecodeString(saltBase64)
	if err != nil {
		return "", err
	}
	return hashPBKDF2Base64(plain, salt), nil
}

func hashPBKDF2Base64(plain string, salt []byte) string {
	dk := pbkdf2.Key([]byte(plain), salt, pbkdf2Iter, pbkdf2KeySize, sha256.New)
	hexDigest := hex.EncodeToString(dk)
	return base64.StdEncoding.EncodeToString([]byte(hexDigest))
}

// InitPasswordSimple generates random password and returns password, hash, salt.
// This is a compatibility function for legacy code that used InitPassword.
// For new code, prefer using GenerateCompliant with policy validation.
func InitPasswordSimple(input string) (string, string, string, error) {
	var plainPassword string
	if input == "" {
		// Generate simple random password (9 chars, letters + digits only)
		pwd, err := GenerateString(Policy{
			MinLength:    9,
			RequireDigit: true,
			RequireLower: true,
		}, 9)
		if err != nil {
			return "", "", "", err
		}
		plainPassword = pwd
	} else {
		plainPassword = input
	}

	salt, saltBase64, err := NewSaltBase64()
	if err != nil {
		return "", "", "", err
	}
	hashBase64 := hashPBKDF2Base64(plainPassword, salt)

	return plainPassword, hashBase64, saltBase64, nil
}
