package utils

import (
	"context"
	"encoding/csv"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/langgenius/dify-enterprise/pkg/util/csvsafe"
)

func DowloadCsv(ctx context.Context, filename string, data [][]string, w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Transfer-Encoding", "chunked")
	w.Header().Set("Content-Disposition", "attachment; filename="+filename)
	w.WriteHeader(http.StatusOK)

	writer := csv.NewWriter(w)
	sanitizer := csvsafe.New()
	for i := range data {
		data[i] = sanitizer.SanitizeSlice(data[i])
	}
	err := writer.WriteAll(data)
	if err != nil {
		return fmt.Errorf("failed to write CSV data: %w", err)
	}

	defer func() {
		if r := recover(); r != nil {
			slog.Error("panic while writing CSV", "error", r)
		}
		writer.Flush()
	}()
	return nil
}
