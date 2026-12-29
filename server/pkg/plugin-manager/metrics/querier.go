package metrics

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	api "github.com/prometheus/client_golang/api"
	promV1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/promql"
)

type MetricQuerier interface {
	QuerySeries(ctx context.Context, expr string, from time.Time, to time.Time, interval time.Duration) ([]Series, error)
	QueryLatest(ctx context.Context, expr string) ([]*Sample, error)
}

type localQuerier struct {
	store *MetricStore
}

func NewMetricQuerier(store *MetricStore, data *conf.Data, logger *slog.Logger) (MetricQuerier, error) {
	if data.Metrics.Source == common.MetricsSourcePrometheus {
		if !data.Prometheus.Enabled {
			return nil, errors.New("metrics datasource is prometheus, but prometheus is not enabled")
		}
		useHttps := strings.HasPrefix(*data.Prometheus.Endpoint, "https://")
		var tlsConfig *tls.Config
		if useHttps {
			tlsConfig = &tls.Config{
				InsecureSkipVerify: data.Prometheus.Insecure,
			}
		}
		httpClient := http.Client{
			Transport: &http.Transport{
				TLSClientConfig: tlsConfig,
			},
			Timeout: data.Prometheus.Timeout.AsDuration(),
		}
		client, err := api.NewClient(api.Config{
			Address: *data.Prometheus.Endpoint,
			Client:  &httpClient,
		})
		if err != nil {
			return nil, err
		}
		return &remoteQuerier{
			client: client,
			logger: logger,
		}, nil
	}
	return &localQuerier{
		store: store,
	}, nil
}

func (impl *localQuerier) QuerySeries(ctx context.Context, expr string, from time.Time, to time.Time, interval time.Duration) ([]Series, error) {
	query, err := impl.store.engine.NewRangeQuery(
		ctx,
		impl.store.db,
		promql.NewPrometheusQueryOpts(true, 0),
		expr,
		from,
		to,
		interval,
	)
	if err != nil {
		return nil, err
	}
	qr := query.Exec(ctx)
	if qr.Err != nil {
		return nil, qr.Err
	}
	matrix, err := qr.Matrix()
	if err != nil {
		return nil, err
	}
	return makeSeries(matrix), nil
}

func lastOverTime(expr string) string {
	// Use explicit step (1s) to ensure subquery finds samples
	// The implicit step from NoStepSubqueryIntervalFn might be too large
	return fmt.Sprintf("last_over_time((%s)[1m:1s])", expr)
}

// QueryLatest implements MetricQuerier.
func (impl *localQuerier) QueryLatest(ctx context.Context, expr string) ([]*Sample, error) {
	q, err := impl.store.engine.NewInstantQuery(
		ctx,
		impl.store.db,
		promql.NewPrometheusQueryOpts(true, time.Hour*24),
		lastOverTime(expr),
		time.Now(),
	)
	if err != nil {
		return nil, err
	}
	qr := q.Exec(ctx)
	if qr.Err != nil {
		return nil, qr.Err
	}
	vector, err := qr.Vector()
	if err != nil {
		return nil, err
	}
	if len(vector) == 0 {
		return nil, errors.New("no data")
	}
	// maybe we should let caller to sum up the values
	ret := make([]*Sample, 0, len(vector))
	for _, point := range vector {
		ret = append(ret, &Sample{
			Value:     float64(point.F),
			Timestamp: point.T,
		})
	}
	return ret, nil
}

func makeSeries(matrix promql.Matrix) []Series {
	ret := make([]Series, 0, len(matrix))
	for _, series := range matrix {
		serData := make([]*Sample, 0, len(series.Floats))
		for _, point := range series.Floats {
			serData = append(serData, &Sample{
				Timestamp: point.T,
				Value:     point.F,
			})
		}
		ret = append(ret, Series{
			Data:   serData,
			Name:   series.Metric.Get(labels.MetricName),
			Labels: series.Metric.Map(),
		})
	}
	return ret
}

func makeSeriesRemote(matrix model.Matrix) []Series {
	ret := make([]Series, 0, len(matrix))
	for _, series := range matrix {
		labels := series.Metric
		labelsMap := make(map[string]string)
		for name, value := range labels {
			labelsMap[string(name)] = string(value)
		}
		serData := make([]*Sample, 0)

		for _, point := range series.Values {
			serData = append(serData, &Sample{
				Timestamp: point.Timestamp.Time().UnixMilli(),
				Value:     float64(point.Value),
			})
		}

		ret = append(ret, Series{
			Data:   serData,
			Name:   string(labels[model.MetricNameLabel]),
			Labels: labelsMap,
		})
	}
	return ret
}

type remoteQuerier struct {
	client api.Client
	logger *slog.Logger
}

func (impl *remoteQuerier) QuerySeries(ctx context.Context, expr string, from time.Time, to time.Time, interval time.Duration) ([]Series, error) {
	vals, _, _, err := promV1.NewAPI(impl.client).QueryRange(ctx, expr, promV1.Range{
		Start: from,
		End:   to,
		Step:  interval,
	})
	if err != nil {
		return nil, err
	}
	matrix, ok := vals.(model.Matrix)
	if !ok {
		impl.logger.Error("failed to convert vals to model.Matrix", "vals", vals)
		return nil, nil
	}
	return makeSeriesRemote(matrix), nil
}

func (impl *remoteQuerier) QueryLatest(ctx context.Context, expr string) ([]*Sample, error) {
	expr = lastOverTime(expr)
	vals, _, _, err := promV1.NewAPI(impl.client).Query(ctx, expr, time.Now())
	if err != nil {
		return nil, err
	}
	vector, ok := vals.(model.Vector)
	if !ok {
		return nil, errors.New("failed to convert vals to model.Vector")
	}
	if len(vector) == 0 {
		return nil, errors.New("no data")
	}
	ret := make([]*Sample, 0, len(vector))
	for _, point := range vector {
		ret = append(ret, &Sample{
			Value:     float64(point.Value),
			Timestamp: point.Timestamp.Time().UnixMilli(),
		})
	}
	return ret, nil
}
