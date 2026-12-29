package appdeploy

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMilliCPUFromCores(t *testing.T) {
	t.Parallel()

	cpu, err := MilliCPUFromCores(4)
	require.NoError(t, err)
	require.Equal(t, MilliCPU(4000), cpu)

	_, err = MilliCPUFromCores(0)
	require.ErrorIs(t, err, ErrInvalidCPU)

	_, err = MilliCPUFromCores(int(math.MaxInt64/MilliCPUPerCore) + 1)
	require.ErrorIs(t, err, ErrInvalidCPU)
}

func TestMilliCPUValid(t *testing.T) {
	t.Parallel()

	require.False(t, MilliCPU(99).Valid())
	require.True(t, MilliCPU(100).Valid())
	require.True(t, MilliCPU(math.MaxInt64).Valid())
}
