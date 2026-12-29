package appdeploy

import (
	"errors"
	"math"
)

// MilliCPU is an exact CPU quantity in thousandths of a core.
type MilliCPU int64

const (
	// MilliCPUPerCore is the number of millicores in one CPU core.
	MilliCPUPerCore MilliCPU = 1000
	// MinMilliCPU is the smallest CPU allocation accepted by AppDeploy.
	MinMilliCPU MilliCPU = 100
)

// ErrInvalidCPU reports a CPU quantity that cannot be represented or allocated.
var ErrInvalidCPU = errors.New("invalid CPU value")

// MilliCPUFromCores converts a whole-core limit to exact millicores.
func MilliCPUFromCores(cores int) (MilliCPU, error) {
	if cores <= 0 || uint64(cores) > uint64(math.MaxInt64)/uint64(MilliCPUPerCore) {
		return 0, ErrInvalidCPU
	}
	return MilliCPU(cores) * MilliCPUPerCore, nil
}

// Valid reports whether the quantity meets the minimum allocation.
func (cpu MilliCPU) Valid() bool {
	return cpu >= MinMilliCPU
}
