package appdeploy

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPreparationFailureKindsAreClosed(t *testing.T) {
	for _, kind := range []PreparationFailureKind{
		PreparationFailureRevisionInvalid,
		PreparationFailureInputInvalid,
		PreparationFailureCredentialUnavailable,
		PreparationFailureRuntimeUnavailable,
		PreparationFailureInternal,
	} {
		require.True(t, kind.Valid(), kind)
	}
	require.False(t, PreparationFailureKind("unexpected").Valid())
}
