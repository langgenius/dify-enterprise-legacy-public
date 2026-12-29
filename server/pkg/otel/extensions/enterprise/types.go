package enterprise

import (
	"encoding/json"
	"time"
)

const (
	Name                          = "dify_enterprise_ext"
	RedisKeyTraceDataTransferred  = "enterprise:otel:exporter:stats:trace:data_transferred"
	RedisKeyMetricDataTransferred = "enterprise:otel:exporter:stats:metric:data_transferred"
	RedisKeyLogDataTransferred    = "enterprise:otel:exporter:stats:log:data_transferred"

	// suffix with {instanceName}
	QueueSizeKeyTrace  = "enterprise:otel:exporter:stats:trace:queue_size"
	QueueSizeKeyMetric = "enterprise:otel:exporter:stats:metric:queue_size"
	QueueSizeKeyLog    = "enterprise:otel:exporter:stats:log:queue_size"

	RedisKeyTraceErrorLogs  = "enterprise:otel:exporter:stats:trace:error_logs"
	RedisKeyMetricErrorLogs = "enterprise:otel:exporter:stats:metric:error_logs"
	RedisKeyLogErrorLogs    = "enterprise:otel:exporter:stats:log:error_logs"
	// each storage is a hash
	RedisKeyStorage = "enterprise:otel:exporter:storage"

	RedisKeyTraceEndpointError  = "enterprise:otel:exporter:stats:trace:error"
	RedisKeyMetricEndpointError = "enterprise:otel:exporter:stats:metric:error"
	RedisKeyLogEndpointError    = "enterprise:otel:exporter:stats:log:error"

	// ErrorLogsMaxLen is the max number of error log entries kept in Redis (bounded list).
	ErrorLogsMaxLen = 100
)

type LogRecord struct {
	Ts         time.Time `json:"ts"`
	Path       string    `json:"path"`
	StatusCode int       `json:"status_code"`
	Message    string    `json:"message"`
}

func (l *LogRecord) Json() string {
	// TODO: performance improvement
	json, _ := json.Marshal(l)
	return string(json)
}
