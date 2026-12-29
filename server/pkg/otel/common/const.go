package common

const (
	SelfTelemetryLabelKey   = "collector_name"
	SelfTelemetryLabelValue = "dify-enterprise-collector"

	MetricAttrExporter = "exporter"
)

type SignalType string

const (
	SignalTypeTrace  SignalType = "trace"
	SignalTypeMetric SignalType = "metric"
	SignalTypeLog    SignalType = "log"
)
