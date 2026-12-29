package biz

import (
	"io"
	"log/slog"
	"math"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func mustMilliCPU(cores float64) appdeploy.MilliCPU {
	return appdeploy.MilliCPU(math.Round(cores * float64(appdeploy.MilliCPUPerCore)))
}
