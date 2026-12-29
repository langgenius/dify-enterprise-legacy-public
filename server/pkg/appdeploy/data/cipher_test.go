package data

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCipher_RoundTripsEmptyPlaintext(t *testing.T) {
	cipher := NewCipher(nil)

	encrypted, err := cipher.Encrypt(t.Context(), nil)
	require.NoError(t, err)

	decrypted, err := cipher.Decrypt(t.Context(), encrypted)
	require.NoError(t, err)
	require.Empty(t, decrypted)
}
