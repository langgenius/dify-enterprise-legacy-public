package password

import (
	"bytes"
	"testing"
)

func TestEncryptDecryptMetrics(t *testing.T) {
	metrics := Metrics{Length: 12, HasDigit: true, HasLower: true, HasUpper: true, HasSpecial: true}
	key := bytes.Repeat([]byte{0x5a}, 32)

	cipher, err := EncryptMetrics(metrics, key)
	if err != nil {
		t.Fatalf("encrypt metrics failed: %v", err)
	}
	if cipher == "" {
		t.Fatalf("ciphertext should not be empty")
	}

	restored, err := DecryptMetrics(cipher, key)
	if err != nil {
		t.Fatalf("decrypt metrics failed: %v", err)
	}
	if restored.Length != metrics.Length || restored.HasSpecial != metrics.HasSpecial {
		t.Fatalf("unexpected metrics after decrypt: %+v", restored)
	}
}
