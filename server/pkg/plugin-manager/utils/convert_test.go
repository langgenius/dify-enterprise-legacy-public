package utils

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMapToProtobufStructDistinguishesNilFromEmpty(t *testing.T) {
	missing, err := MapToProtobufStruct(nil)
	require.NoError(t, err)
	require.Nil(t, missing)

	empty, err := MapToProtobufStruct(map[string]any{})
	require.NoError(t, err)
	require.NotNil(t, empty)
	require.Empty(t, empty.AsMap())
}
