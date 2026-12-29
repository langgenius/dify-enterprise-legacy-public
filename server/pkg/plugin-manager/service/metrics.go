package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/metrics"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd"
	"github.com/langgenius/dify-enterprise/pkg/util/converters"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	corev1 "k8s.io/api/core/v1"
)

const (
	maxSamples = 1280

	metricNameCpu       = "cpu"
	metricNameMemory    = "memory"
	metricNameNetworkRx = "network-rx"
	metricNameNetworkTx = "network-tx"

	// front-end relies on these series names, modify with caution
	cpuLimitSeriesName    = "cpu_limit"
	memoryLimitSeriesName = "memory_limit"
)

var (
	mapMetricName = map[v1.MetricName]string{
		v1.MetricName_METRIC_NAME_CPU:        metricNameCpu,
		v1.MetricName_METRIC_NAME_MEMORY:     metricNameMemory,
		v1.MetricName_METRIC_NAME_NETWORK_RX: metricNameNetworkRx,
		v1.MetricName_METRIC_NAME_NETWORK_TX: metricNameNetworkTx,
	}
	ErrNoData = errors.New("no data")

	seriesConverter = converters.ConverterFunc[[]metrics.Series, *v1.QueryTimeseriesMetricsReply](
		func(serieses []metrics.Series) *v1.QueryTimeseriesMetricsReply {
			makeMetricDataSample := func(timestamp int64, value float64) *v1.MetricDataSample {
				return &v1.MetricDataSample{
					Timestamp: timestamppb.New(time.UnixMilli(timestamp)),
					Value:     &value,
				}
			}

			makeMetricSeries := func(series metrics.Series) *v1.MetricSeries {
				metricDataSamples := make([]*v1.MetricDataSample, 0, len(series.Data))
				for _, sample := range series.Data {
					metricDataSamples = append(metricDataSamples, makeMetricDataSample(sample.Timestamp, sample.Value))
				}
				return &v1.MetricSeries{
					Name:   series.Name,
					Labels: series.Labels,
					Data:   metricDataSamples,
				}
			}
			metricSerieses := make([]*v1.MetricSeries, 0, len(serieses))
			for _, series := range serieses {
				metricSerieses = append(metricSerieses, makeMetricSeries(series))
			}
			return &v1.QueryTimeseriesMetricsReply{
				Serieses: metricSerieses,
			}
		},
	)
)

type MetricsService struct {
	v1.UnimplementedPluginManagerMetricsServer
	querier metrics.MetricQuerier
	rm      plugincrd.PluginResourceManager
	conf    *conf.Server
	logger  *slog.Logger
}

func NewMetricsService(
	querier metrics.MetricQuerier,
	rm plugincrd.PluginResourceManager,
	conf *conf.Server,
	data *conf.Data,
	features *common.Environment,
	logger *slog.Logger,
) v1.PluginManagerMetricsServer {
	if data.Metrics.Source == common.MetricsSourceDisabled {
		return &NoopMetricsService{}
	}
	return &MetricsService{
		querier: querier,
		rm:      rm,
		conf:    conf,
		logger:  logger,
	}
}

func NewMetricOptions(conf *conf.Data, serverConf *conf.Server) *metrics.MetricStoreOptions {
	defaultOpts := metrics.DefaultCollectorOptions()
	if conf.Metrics != nil {
		if conf.Metrics.TmpDir != "" {
			defaultOpts.TSDBTempDir = conf.Metrics.TmpDir
		}
		if conf.Metrics.RetainPeriod != nil {
			defaultOpts.MetricRetainPeriod = conf.Metrics.RetainPeriod.AsDuration()
		}
		if conf.Metrics.TsdbBlockSizeLimitBytes != 0 {
			defaultOpts.TSDBBlockSizeLimit = conf.Metrics.TsdbBlockSizeLimitBytes
		}
		if conf.Metrics.ScrapeTimeout != nil {
			defaultOpts.ScrapeTimeout = conf.Metrics.ScrapeTimeout.AsDuration()
		}
		if conf.Metrics.ScrapeInterval != nil {
			defaultOpts.ScrapeInterval = conf.Metrics.ScrapeInterval.AsDuration()
		}
	}
	defaultOpts.ScrapeWhitelist = []string{
		"container_cpu_usage_seconds_total",
		"container_memory_working_set_bytes",
		"container_network_receive_bytes_total",
		"container_network_transmit_bytes_total",
	}
	ns := "default"
	if serverConf.PluginManager.Namespace != "" {
		ns = serverConf.PluginManager.Namespace
	}
	defaultOpts.NamespaceWhitelist = []string{
		ns,
	}
	return defaultOpts
}

func (s *MetricsService) QueryTimeseriesMetrics(
	ctx context.Context,
	req *v1.QueryTimeseriesMetricsRequest,
) (*v1.QueryTimeseriesMetricsReply, error) {

	dp, err := s.rm.GetPlugin(ctx, s.conf.PluginManager.Namespace, req.PluginInstanceId)
	if err != nil {
		return nil, err
	}
	pods, err := s.rm.ListRunnerPods(dp)
	if err != nil {
		return nil, err
	}

	var serieses []metrics.Series
	var start time.Time = time.Now().Add(-time.Hour * 24)
	var stop time.Time = time.Now()
	var step time.Duration = time.Minute * 10
	if req.Start != nil {
		start = req.Start.AsTime()
	}
	if req.End != nil {
		stop = req.End.AsTime()
	}
	if req.StepMillis != 0 {
		step = time.Duration(req.StepMillis) * time.Millisecond
	}
	for _, pod := range pods {
		series, err := s.queryPodMetrics(ctx, pod, mapMetricName[req.MetricName], start, stop, step)
		if err != nil {
			s.logger.Error("failed to query pod metrics", "error", err)
			continue
		}
		serieses = append(serieses, series...)
	}

	if req.MetricName == v1.MetricName_METRIC_NAME_CPU && len(serieses) > 0 {
		cpuLimit := serieses[0].DeepCopy()
		cpuLimit.SetConstant(float64(dp.Spec.Resources.Limits.Cpu().AsApproximateFloat64()))
		cpuLimit.SetLabels(map[string]string{
			"plugin_instance_id": dp.Name,
		})
		cpuLimit.Name = cpuLimitSeriesName
		serieses = append(serieses, *cpuLimit)
	}
	if req.MetricName == v1.MetricName_METRIC_NAME_MEMORY && len(serieses) > 0 {
		memoryLimit := serieses[0].DeepCopy()
		// we need to double the limit because there are two containers per pod
		memoryLimit.SetConstant(float64(dp.Spec.Resources.Limits.Memory().Value()))
		memoryLimit.SetLabels(map[string]string{
			"plugin_instance_id": dp.Name,
		})
		memoryLimit.Name = memoryLimitSeriesName
		serieses = append(serieses, *memoryLimit)
	}
	ret := seriesConverter(serieses)
	ret.Serieses = nilPadding(ret.Serieses, start, stop, step)
	return ret, nil
}

// padding nil values as nil (for frontend display)
func nilPadding(series []*v1.MetricSeries, start, stop time.Time, step time.Duration) []*v1.MetricSeries {
	ret := make([]*v1.MetricSeries, 0, len(series))
	for _, s := range series {
		ret = append(ret, nilPaddingSeries(s, start, stop, step))
	}
	return ret
}
func nilPaddingSeries(series *v1.MetricSeries, start, stop time.Time, step time.Duration) *v1.MetricSeries {
	allNilSeries := make([]*v1.MetricDataSample, 0, int(stop.Sub(start)/step))
	for i := start.UnixMilli(); i <= stop.UnixMilli(); i += step.Milliseconds() {
		allNilSeries = append(allNilSeries, &v1.MetricDataSample{
			Timestamp: timestamppb.New(time.UnixMilli(i)),
			Value:     nil,
		})
	}
	outerIndex := len(allNilSeries) - 1
	for i := len(series.Data) - 1; i >= 0; i-- {
		allNilSeries[outerIndex] = series.Data[i]
		outerIndex--
	}
	return &v1.MetricSeries{
		Name:   series.Name,
		Labels: series.Labels,
		Data:   allNilSeries,
	}
}

func (s MetricsService) queryPodMetrics(ctx context.Context, pod *corev1.Pod, metricName string, start, stop time.Time, step time.Duration) ([]metrics.Series, error) {
	expr, ok := queryExprForPod(metricName, pod.Name)
	if !ok {
		return nil, status.Errorf(codes.InvalidArgument, "invalid metric name: %s", metricName)
	}
	start, stop, step = ensureMaxSamples(start, stop, step)
	series, err := s.querier.QuerySeries(ctx, expr, start, stop, step)
	if err != nil {
		return nil, err
	}
	if len(series) == 0 {
		return nil, ErrNoData
	}
	// pods with multiple containers or network interfaces have multiple series
	// we treat all-zero series as trivial and filter them out
	for i := range series {
		series[i].Name = metricName
	}
	return series, nil
}

func queryExprForPod(metricName, podName string) (string, bool) {
	switch metricName {
	case metricNameCpu:
		return fmt.Sprintf(`rate(container_cpu_usage_seconds_total{pod="%s", container!=""}[1m])`, podName), true
	case metricNameMemory:
		return fmt.Sprintf(`container_memory_working_set_bytes{pod="%s", container!=""}`, podName), true
	case metricNameNetworkRx:
		return fmt.Sprintf(`rate(container_network_receive_bytes_total{pod="%s"}[1m])`, podName), true
	case metricNameNetworkTx:
		return fmt.Sprintf(`rate(container_network_transmit_bytes_total{pod="%s"}[1m])`, podName), true
	}
	return "", false
}

// if the given step is too small, we will extend it to ensure no more than maxSamples samples are returned
func ensureMaxSamples(start, stop time.Time, step time.Duration) (time.Time, time.Time, time.Duration) {
	duration := stop.Sub(start)
	numSamples := int(duration / step)
	if numSamples > maxSamples {
		step = duration / time.Duration(maxSamples)
	}
	return start, stop, step
}

type NoopMetricsService struct {
	v1.UnimplementedPluginManagerMetricsServer
}

func (s *NoopMetricsService) QueryTimeseriesMetrics(ctx context.Context, req *v1.QueryTimeseriesMetricsRequest) (*v1.QueryTimeseriesMetricsReply, error) {
	return &v1.QueryTimeseriesMetricsReply{}, nil
}
