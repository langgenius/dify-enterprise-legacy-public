package sysconf

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEncryptWithKeyPair_RoundTrip(t *testing.T) {
	kp, err := GenerateKeyPair()
	require.NoError(t, err)

	cases := []string{
		"hello world",
		"",  // empty plaintext should round-trip cleanly
		"refresh_token_with_dashes-and_underscores-123-XYZ.abc",
		"unicode 你好 こんにちは 🎉",
		// Approximate the size of a real OIDC refresh_token (Keycloak / Okta).
		"eyJhbGciOiJIUzI1NiIsInR5cCIgOiAiSldUIiwia2lkIiA6ICIxYWFiYmNjLWRkZWVmZi0xMjM0LTU2Nzg5MGFiY2RlZiJ9." +
			"eyJleHAiOjE3MjQwOTc4OTQsImlhdCI6MTcyNDA5NjA5NCwianRpIjoiOTk5IiwiaXNzIjoiaHR0cHM6Ly9rZXljbG9hay9k" +
			"aWZ5LXRlc3QiLCJhdWQiOiJodHRwczovL2tleWNsb2FrL2RpZnktdGVzdCJ9.dummy-signature-payload",
	}
	for _, plaintext := range cases {
		ciphertext, err := EncryptWithKeyPair(plaintext, kp)
		require.NoError(t, err, "encrypt %q", plaintext)

		got, err := DecryptWithKeyPair(ciphertext, kp)
		require.NoError(t, err, "decrypt %q", plaintext)
		require.Equal(t, plaintext, got)
	}
}

func TestEncryptWithKeyPair_DifferentNonceEachCall(t *testing.T) {
	kp, err := GenerateKeyPair()
	require.NoError(t, err)

	plaintext := "same-input-twice"
	c1, err := EncryptWithKeyPair(plaintext, kp)
	require.NoError(t, err)
	c2, err := EncryptWithKeyPair(plaintext, kp)
	require.NoError(t, err)
	require.NotEqual(t, c1, c2,
		"two encryptions of the same plaintext must produce different ciphertexts (AES-GCM nonce)")
}

func TestDecryptWithKeyPair_WrongKeypair(t *testing.T) {
	kp1, err := GenerateKeyPair()
	require.NoError(t, err)
	kp2, err := GenerateKeyPair()
	require.NoError(t, err)

	ciphertext, err := EncryptWithKeyPair("secret", kp1)
	require.NoError(t, err)

	_, err = DecryptWithKeyPair(ciphertext, kp2)
	require.Error(t, err, "decrypt with wrong keypair must fail")
}
