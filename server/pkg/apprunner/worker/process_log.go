package worker

import (
	"bufio"
	"errors"
	"io"
	"log/slog"
	"regexp"
)

var (
	workerLogAuthorizationPattern = regexp.MustCompile(`(?i)((?:\\?["'])?authorization(?:\\?["'])?\s*[:=]\s*)((?:\\?["'])(?:\\.|[^"'\\])*(?:\\?["'])|[^\r\n,}]+)`)
	workerLogBearerPattern        = regexp.MustCompile(`(?i)(\bbearer\s+)([^\s,]+)`)
	workerLogSensitivePattern     = regexp.MustCompile(`(?i)((?:\\?["'])?(?:access[_-]?token|token|api[_-]?key|secret|password|bearer|grant)(?:\\?["'])?\s*[:=]\s*)((?:\\?["'])(?:\\.|[^"'\\])*(?:\\?["'])|[^\s,}\]]+)`)
)

const (
	processLogReadBuffer = 64 << 10
	processLogLineLimit  = 1 << 20
)

func readProcessLogLines(r io.Reader, consume func(line string, truncated bool)) error {
	reader := bufio.NewReaderSize(r, processLogReadBuffer)
	line := make([]byte, 0, processLogReadBuffer)
	truncated := false
	for {
		fragment, more, err := reader.ReadLine()
		if remaining := processLogLineLimit - len(line); remaining > 0 {
			if len(fragment) > remaining {
				line = append(line, fragment[:remaining]...)
				truncated = true
			} else {
				line = append(line, fragment...)
			}
		} else if len(fragment) > 0 {
			truncated = true
		}
		if more {
			continue
		}
		if err == nil || len(line) > 0 {
			consume(string(line), truncated)
		}
		line = line[:0]
		truncated = false
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func logPipe(logger *slog.Logger, r io.Reader, stream string, workerID int) {
	err := readProcessLogLines(r, func(line string, truncated bool) {
		if truncated {
			logger.Warn("process log line exceeded limit", "worker_id", workerID, "stream", stream, "limit_bytes", processLogLineLimit)
		}
		logger.Info("apprunner python worker log", "worker_id", workerID, "stream", stream, "message", sanitizeWorkerLogMessage(line))
	})
	if err != nil {
		logger.Warn("read apprunner python worker log", "worker_id", workerID, "stream", stream, "error", err)
	}
}

func sanitizeWorkerLogMessage(message string) string {
	message = workerLogAuthorizationPattern.ReplaceAllString(message, `$1"[REDACTED]"`)
	message = workerLogBearerPattern.ReplaceAllString(message, `$1"[REDACTED]"`)
	return workerLogSensitivePattern.ReplaceAllString(message, `$1"[REDACTED]"`)
}
