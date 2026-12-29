package metrics

import (
	"maps"
	"os"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/util/slice"
)

type Series struct {
	Name   string
	Labels map[string]string
	Data   []*Sample
}

func (s *Series) DeepCopy() *Series {
	labels := make(map[string]string)
	maps.Copy(labels, s.Labels)
	return &Series{
		Name:   s.Name,
		Labels: labels,
		Data: slice.Map(s.Data, func(s *Sample) *Sample {
			return s.DeepCopy()
		}),
	}
}

func (s *Series) SetConstant(value float64) {
	for _, sample := range s.Data {
		sample.Value = value
	}
}

func (s *Series) SetLabels(labels map[string]string) {
	maps.Copy(s.Labels, labels)
}

type Sample struct {
	Value     float64 `json:"value"`
	Timestamp int64   `json:"timestamp"`
}

func (s *Sample) DeepCopy() *Sample {
	return &Sample{
		Value:     s.Value,
		Timestamp: s.Timestamp,
	}
}

type TimeSeriesProperties struct {
	From time.Time
	To   time.Time
	Step time.Duration
}

type MetricStoreOptions struct {
	KubeletCadvisorMetricPath string
	ScrapeTimeout             time.Duration
	ScrapeInterval            time.Duration
	ScrapeWhitelist           []string
	NamespaceWhitelist        []string
	MetricRetainPeriod        time.Duration
	TSDBBlockSizeLimit        int64
	TSDBTempDir               string
	TSDBCompactionDelay       time.Duration
}

func DefaultCollectorOptions() *MetricStoreOptions {
	return &MetricStoreOptions{
		ScrapeTimeout:       defaultScrapeReadTimeout,
		ScrapeInterval:      defaultScrapeInterval,
		MetricRetainPeriod:  defaultRetainPeriod,
		TSDBBlockSizeLimit:  defaltTsdbBlockSizeLimit,
		TSDBTempDir:         os.TempDir(),
		TSDBCompactionDelay: defaultTsdbCompactionDelay,
		ScrapeWhitelist:     nil,
		NamespaceWhitelist:  nil,
	}
}
