package metrics

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path"
	"time"

	promDto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/promql"
	"github.com/prometheus/prometheus/tsdb"
)

type MetricStore struct {
	retainPeriod       time.Duration
	metrics            map[string][]*promDto.Metric
	db                 *tsdb.DB
	engine             *promql.Engine
	ctx                context.Context
	cancel             context.CancelFunc
	metricsWhitelist   map[string]struct{}
	namespaceWhitelist map[string]struct{}
}

func NewMetricsStore(opts *MetricStoreOptions) (*MetricStore, error) {
	options := tsdb.DefaultOptions()
	options.WALSegmentSize = -1
	options.RetentionDuration = opts.MetricRetainPeriod.Milliseconds()
	options.MaxBytes = opts.TSDBBlockSizeLimit
	options.EnableMemorySnapshotOnShutdown = false
	options.CompactionDelay = opts.TSDBCompactionDelay
	options.MaxBlockChunkSegmentSize = 1024 * 1024 * 5

	dataPath := path.Join(opts.TSDBTempDir, "tsdb-data")

	_ = os.RemoveAll(dataPath)
	db, err := tsdb.Open(dataPath, nil, nil, options, tsdb.NewDBStats())
	if err != nil {
		return nil, err
	}
	engine := promql.NewEngine(promql.EngineOpts{
		MaxSamples:    32768,
		Timeout:       time.Minute,
		LookbackDelta: time.Minute,
		NoStepSubqueryIntervalFn: func(rangeMillis int64) int64 {
			return rangeMillis / 1000
		},
	})
	ctx := context.Background()
	ctx, cancel := context.WithCancel(ctx)
	metricsWhitelist := make(map[string]struct{})
	namespaceWhitelist := make(map[string]struct{})
	for _, v := range opts.ScrapeWhitelist {
		metricsWhitelist[v] = struct{}{}
	}
	for _, v := range opts.NamespaceWhitelist {
		namespaceWhitelist[v] = struct{}{}
	}
	if len(metricsWhitelist) == 0 {
		metricsWhitelist = nil
	}
	if len(namespaceWhitelist) == 0 {
		namespaceWhitelist = nil
	}
	return &MetricStore{
		cancel:             cancel,
		ctx:                ctx,
		retainPeriod:       opts.MetricRetainPeriod,
		metrics:            make(map[string][]*promDto.Metric),
		db:                 db,
		engine:             engine,
		metricsWhitelist:   metricsWhitelist,
		namespaceWhitelist: namespaceWhitelist,
	}, nil
}

func (store *MetricStore) saveMetricsText(t int64, metricsText []byte) {
	store.saveMetricsTextRaw(t, metricsText)
}

// saveMetricsTextRaw stores raw metric text using a much simpler approach
func (store *MetricStore) saveMetricsTextRaw(t int64, metricsText []byte) {
	// Parse metrics but store them as simple float64 values without type-specific logic
	parser := expfmt.NewTextParser(model.UTF8Validation)
	parsed, err := parser.TextToMetricFamilies(bytes.NewBuffer(metricsText))
	if err != nil {
		slog.Error("failed to parse metrics text", "error", err)
		return
	}

	appender := store.db.Appender(store.ctx)

	for name, family := range parsed {
		for _, metric := range family.Metric {
			// Extract labels
			lbs := []labels.Label{
				{Name: labels.MetricName, Value: name},
			}
			for _, label := range metric.Label {
				lbs = append(lbs, labels.Label{Name: *label.Name, Value: *label.Value})
			}
			namespace := ""
			for _, label := range lbs {
				if label.Name == "namespace" {
					namespace = label.Value
					break
				}
			}

			if store.metricsWhitelist != nil {
				if _, ok := store.metricsWhitelist[name]; !ok {
					continue
				}
			}
			if store.namespaceWhitelist != nil {
				if _, ok := store.namespaceWhitelist[namespace]; !ok {
					continue
				}
			}

			// Extract value based on any available type - much simpler than complex type handling
			var value float64
			switch {
			case metric.Gauge != nil:
				value = metric.Gauge.GetValue()
			case metric.Counter != nil:
				value = metric.Counter.GetValue()
			case metric.Untyped != nil:
				value = metric.Untyped.GetValue()
			case metric.Summary != nil:
				// For summaries, just store the sample count as the main value
				value = float64(metric.Summary.GetSampleCount())
			case metric.Histogram != nil:
				// For histograms, just store the sample count as the main value
				value = float64(metric.Histogram.GetSampleCount())
			default:
				continue // Skip unknown types
			}
			_, err := appender.Append(0, labels.New(lbs...), t, value)
			if err != nil {
				slog.Error("failed to append metric", "error", err)
				continue
			}
		}
	}

	err = appender.Commit()
	if err != nil {
		slog.Error("failed to commit metrics", "error", err)
	}
}
