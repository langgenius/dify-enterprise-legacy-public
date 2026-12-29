package password

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const (
	nonceSize = 12
)

// EncryptMetrics serialises and encrypts metrics using AES-256-GCM, returning base64(nonce|cipher|tag).
func EncryptMetrics(metrics Metrics, key []byte) (string, error) {
	if len(key) != 32 {
		return "", fmt.Errorf("password: metrics key must be 32 bytes (got %d)", len(key))
	}

	payload, err := json.Marshal(metrics)
	if err != nil {
		return "", err
	}

	nonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	ciphertext := gcm.Seal(nil, nonce, payload, nil)
	buf := append(nonce, ciphertext...)
	return base64.StdEncoding.EncodeToString(buf), nil
}

// DecryptMetrics decrypts base64(nonce|cipher|tag) payload back to Metrics.
func DecryptMetrics(cipherTextBase64 string, key []byte) (Metrics, error) {
	if len(key) != 32 {
		return Metrics{}, fmt.Errorf("password: metrics key must be 32 bytes (got %d)", len(key))
	}
	raw, err := base64.StdEncoding.DecodeString(cipherTextBase64)
	if err != nil {
		return Metrics{}, err
	}
	if len(raw) < nonceSize {
		return Metrics{}, errors.New("password: ciphertext too short")
	}

	nonce := raw[:nonceSize]
	cipherPayload := raw[nonceSize:]

	block, err := aes.NewCipher(key)
	if err != nil {
		return Metrics{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return Metrics{}, err
	}

	plain, err := gcm.Open(nil, nonce, cipherPayload, nil)
	if err != nil {
		return Metrics{}, err
	}

	var metrics Metrics
	if err := json.Unmarshal(plain, &metrics); err != nil {
		return Metrics{}, err
	}
	return metrics, nil
}
