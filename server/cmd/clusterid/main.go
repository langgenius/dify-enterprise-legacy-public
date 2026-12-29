package main

import (
	"log/slog"
	"os"

	"github.com/langgenius/dify-enterprise/pkg/clusterid"
)

func main() {
	mode, id, err := clusterid.ClusterID()
	if err != nil {
		slog.Error("failed to get cluster id", "error", err)
		os.Exit(1)
	}
	slog.Info("Mode: " + mode)
	slog.Info("ID: " + id)
}
