package biz

import (
	"errors"
	"fmt"
	"testing"

	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
	"github.com/stretchr/testify/require"
)

func TestModelCredentialJobWriteFailureSeparatesInvalidCredentialsFromUnavailableProvider(t *testing.T) {
	for _, fallback := range []string{"CREDENTIAL_CREATE_FAILED", "CREDENTIAL_ROTATION_FAILED"} {
		rejected := credentialWriteFailure(fmt.Errorf("validation: %w", pcerrors.ErrInvalidCredentials), fallback)
		require.Equal(t, "INVALID_MODEL_CREDENTIALS", rejected.code)
		require.False(t, rejected.retryable)

		unavailable := credentialWriteFailure(errors.New("model provider unavailable"), fallback)
		require.Equal(t, fallback, unavailable.code)
		require.True(t, unavailable.retryable)
	}
}
