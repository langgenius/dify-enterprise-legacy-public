package metrics

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

const (
	defaultKubeletCadvisorMetricPath = "/metrics/cadvisor"
	defaultKubeletMetricPath         = "/metrics"
	defaultScrapeReadTimeout         = time.Second * 5
	defaultScrapeInterval            = time.Second * 20
	defaultRetainPeriod              = time.Hour * 24 * 7
	defaltTsdbBlockSizeLimit         = 512 * 1024 * 1024
	defaultTsdbCompactionDelay       = time.Minute * 10
	// built-in metrics, see https://kubernetes.io/docs/reference/instrumentation/metrics
)

type MetricsCollector interface {
	Start(ctx context.Context)
	Stop(ctx context.Context)
}

// K8sNodeMetricsCollector collects kubelets' metrics
// requires node/proxy perm
// - apiGroups: [""]
// resources:
// - nodes/proxy
// verbs:
// - get
type K8sNodeMetricsCollector struct {
	endpoints  []string
	k8sConfig  *rest.Config
	httpClient *http.Client
	store      *MetricStore
	opts       *MetricStoreOptions
	logger     *slog.Logger
}

func NewNodeMetricsCollector(
	cfg *rest.Config,
	opts *MetricStoreOptions,
	store *MetricStore,
	features *common.Environment,
	logger *slog.Logger,
	dataConfig *conf.Data,
) (MetricsCollector, error) {

	switch dataConfig.Metrics.Source {
	case common.MetricsSourceDisabled:
		logger.Info("metrics source is disabled, using noop metrics collector")
		return &noopMetricsCollector{}, nil
	case common.MetricsSourcePrometheus:
		logger.Info("metrics source is prometheus, using prometheus metrics collector")
		return &noopMetricsCollector{}, nil
	case common.MetricsSourceCadvisor:
		logger.Info("metrics source is cadvisor, using cadvisor metrics collector")
		nodeClient, err := kubernetes.NewForConfig(cfg)
		if err != nil {
			return nil, err
		}
		ctx := context.Background()
		nodes, err := nodeClient.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}

		endpoints := make([]string, 0)
		for _, node := range nodes.Items {
			endpoints = append(endpoints, fmt.Sprintf("%s/api/v1/nodes/%s/proxy", cfg.Host, node.Name))
		}

		httpClient, err := rest.HTTPClientFor(cfg)
		httpClient.Timeout = opts.ScrapeTimeout

		if err != nil {
			return nil, err
		}
		// TODO: configurable data path
		return &K8sNodeMetricsCollector{
			endpoints:  endpoints,
			k8sConfig:  cfg,
			httpClient: httpClient,
			store:      store,
			opts:       opts,
			logger:     logger,
		}, nil
	default:
		return nil, errors.New("invalid metrics source")
	}

}

func (c *K8sNodeMetricsCollector) Start(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
			c.doCollect()
			time.Sleep(c.opts.ScrapeInterval)
		}
	}
}

func (c *K8sNodeMetricsCollector) Stop(ctx context.Context) {

}

func (c *K8sNodeMetricsCollector) scrapeAndSave(t int64, endpoint string) {
	c.logger.Info("scraping and saving metrics", "endpoint", endpoint)
	resp, err := c.httpClient.Get(endpoint)
	if err != nil {
		c.logger.Error("failed to get metrics", "error", err)
		return
	}
	metricsText, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		c.logger.Error("failed to read metrics body", "error", err)
		return
	}
	c.store.saveMetricsText(t, metricsText)
}

func (c *K8sNodeMetricsCollector) doCollectCadvisor(t int64, endpoint string) {
	c.scrapeAndSave(t, fmt.Sprintf("%s%s", endpoint, defaultKubeletCadvisorMetricPath))
}

func (c *K8sNodeMetricsCollector) doCollectNode(t int64, endpoint string) {
	c.scrapeAndSave(t, fmt.Sprintf("%s%s", endpoint, defaultKubeletMetricPath))
}

func (c *K8sNodeMetricsCollector) doCollect() {
	// unified timestamp for each scrape task.
	t := time.Now().UnixMilli()
	wg := sync.WaitGroup{}
	for _, endpoint := range c.endpoints {
		wg.Add(1)
		go func(endpoint string) {
			defer wg.Done()
			c.doCollectCadvisor(t, endpoint)
			c.doCollectNode(t, endpoint)
		}(endpoint)
	}
	wg.Wait()
}
