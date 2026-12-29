package enterprise

import (
	"os"

	"github.com/langgenius/dify-enterprise/pkg/otel/common"
)

func GetDataTransferKey(mode common.SignalType) string {
	switch mode {
	case common.SignalTypeTrace:
		return RedisKeyTraceDataTransferred
	case common.SignalTypeLog:
		return RedisKeyLogDataTransferred
	default:
		return RedisKeyMetricDataTransferred
	}
}

func GetErrorLogsKey(mode common.SignalType) string {
	switch mode {
	case common.SignalTypeTrace:
		return RedisKeyTraceErrorLogs
	case common.SignalTypeLog:
		return RedisKeyLogErrorLogs
	default:
		return RedisKeyMetricErrorLogs
	}
}

func GetQueueSizeKey(mode common.SignalType) string {
	return GetQueueSizeKeyPrefix(mode) + ":" + getCurrentInstanceName()
}

func GetQueueSizeKeyPrefix(mode common.SignalType) string {
	switch mode {
	case common.SignalTypeTrace:
		return QueueSizeKeyTrace
	case common.SignalTypeLog:
		return QueueSizeKeyLog
	default:
		return QueueSizeKeyMetric
	}
}

func GetEndpointErrorKey(mode common.SignalType) string {
	switch mode {
	case common.SignalTypeTrace:
		return RedisKeyTraceEndpointError
	case common.SignalTypeLog:
		return RedisKeyLogEndpointError
	default:
		return RedisKeyMetricEndpointError
	}
}

func getCurrentInstanceName() string {
	ret := os.Getenv("HOST_NAME")
	if ret == "" {
		ret = "localhost"
	}
	return ret
}
