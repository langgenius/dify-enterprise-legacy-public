package metrics

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"

	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	"github.com/stretchr/testify/assert"
)

func TestStore(t *testing.T) {
	ctx := context.Background()
	store, err := NewMetricsStore(DefaultCollectorOptions())
	assert.Nil(t, err)
	var millis int64 = time.Now().UnixMilli()
	metrics := `
container_cpu_usage_seconds_total{container="",cpu="total",id="/kubelet.slice/kubelet-kubepods.slice/kubelet-kubepods-poda3f8f7a5_9229_4304_a66d_bfbcae958530.slice",image="",name="",namespace="default",pod="test-pod"} 3.969221 {millis}
container_cpu_usage_seconds_total{container="",cpu="total",id="/kubelet.slice/kubelet-kubepods.slice/kubelet-kubepods-poda3f8f7a5_9229_4304_a66d_bfbcae958530.slice/cri-containerd-dda490b459ebaa167ed6beadbdc0a96ef319398d68df1d7f6e1f0f514154a625.scope",image="registry.k8s.io/pause:3.10",name="dda490b459ebaa167ed6beadbdc0a96ef319398d68df1d7f6e1f0f514154a625",namespace="default",pod="test-pod"} 0.010637 {millis}
container_cpu_usage_seconds_total{container="ubuntu-container",cpu="total",id="/kubelet.slice/kubelet-kubepods.slice/kubelet-kubepods-poda3f8f7a5_9229_4304_a66d_bfbcae958530.slice/cri-containerd-2e0c7cdc0f6114ef8379438749546a1cc865508b1aeab84ead39ceab6e413443.scope",image="docker.io/library/ubuntu:latest",name="2e0c7cdc0f6114ef8379438749546a1cc865508b1aeab84ead39ceab6e413443",namespace="default",pod="test-pod"} 3.921354 {millis}
container_memory_working_set_bytes{container="",id="/kubelet.slice/kubelet-kubepods.slice/kubelet-kubepods-poda3f8f7a5_9229_4304_a66d_bfbcae958530.slice",image="",name="",namespace="default",pod="test-pod"} 6.631424e+06 {millis}
container_memory_working_set_bytes{container="",id="/kubelet.slice/kubelet-kubepods.slice/kubelet-kubepods-poda3f8f7a5_9229_4304_a66d_bfbcae958530.slice/cri-containerd-dda490b459ebaa167ed6beadbdc0a96ef319398d68df1d7f6e1f0f514154a625.scope",image="registry.k8s.io/pause:3.10",name="dda490b459ebaa167ed6beadbdc0a96ef319398d68df1d7f6e1f0f514154a625",namespace="default",pod="test-pod"} 208896 {millis}
container_memory_working_set_bytes{container="ubuntu-container",id="/kubelet.slice/kubelet-kubepods.slice/kubelet-kubepods-poda3f8f7a5_9229_4304_a66d_bfbcae958530.slice/cri-containerd-2e0c7cdc0f6114ef8379438749546a1cc865508b1aeab84ead39ceab6e413443.scope",image="docker.io/library/ubuntu:latest",name="2e0c7cdc0f6114ef8379438749546a1cc865508b1aeab84ead39ceab6e413443",namespace="default",pod="test-pod"} 6.373376e+06 {millis}
`
	for _, t := range []int64{millis - 3000, millis - 2000, millis - 1000, millis, millis + 1000, millis + 2000, millis + 3000} {
		metrics = strings.ReplaceAll(metrics, "{millis}", fmt.Sprintf("%d", t))
		store.saveMetricsText(t, []byte(metrics))
	}

	querier, err := NewMetricQuerier(store, &conf.Data{
		Metrics: &conf.Data_Metrics{
			Source: common.MetricsSourceCadvisor,
		},
		Prometheus: &conf.Data_Prometheus{
			Enabled: false,
		},
	}, slog.Default())
	assert.Nil(t, err)

	series, err := querier.QuerySeries(
		ctx,
		`container_cpu_usage_seconds_total{pod != "", pod =~ "test.*", container != ""}`,
		time.UnixMilli(millis-3000),
		time.UnixMilli(millis+3000),
		time.Second,
	)

	assert.Nil(t, err)
	assert.Len(t, series, 1)
	assert.Len(t, series[0].Data, 7)

	instant, err := querier.QueryLatest(
		ctx,
		`container_cpu_usage_seconds_total{ pod =~ "test.*"}`,
	)
	assert.Nil(t, err)
	assert.Equal(t, instant[0].Value, 3.969221)
	// samples from future are not included
	// thus ts is current time
	assert.True(t, approxEqual(instant[0].Timestamp, millis), "timestamp: %d, expected: %d", instant[0].Timestamp, millis)

}

// func TestSize(t *testing.T) {
// 	// we have 2000 pods in the cluster, each have 50 metrics, sampled every 10 seconds

// 	// Create store with 1-month retention period
// 	opts := DefaultCollectorOptions()
// 	opts.TSDBBlockSizeLimit = 1024 * 1024 * 200
// 	opts.MetricRetainPeriod = time.Hour * 24 * 30 // 1 month
// 	opts.TSDBCompactionDelay = time.Second * 5
// 	store, err := NewMetricsStore(opts)
// 	assert.Nil(t, err)

// 	sampleIntervalSeconds := int64(20)

// 	// Generate mock metrics for 2000 pods with 50 metrics each
// 	numPods := 1000
// 	metricsPerPod := 4

// 	// Generate data for the past 7 days (to simulate realistic data volume)
// 	now := time.Now()
// 	startTime := now.Add(-7 * 24 * time.Hour)

// 	// Calculate total samples: 7 days * 24 hours * 3600 seconds / 10 seconds interval = 60,480 samples per metric
// 	totalSamples := int64(24 * 3600 / sampleIntervalSeconds)

// 	t.Logf("Generating %d pods with %d metrics each, %d samples per metric over 7 days",
// 		numPods, metricsPerPod, totalSamples)

// 	// Generate and save metrics in batches to avoid memory issues
// 	initTs := int64(startTime.Second())
// 	for sampleIdx := int64(0); sampleIdx < totalSamples; sampleIdx++ {
// 		timestampMs := (initTs + sampleIdx*sampleIntervalSeconds) * 1000
// 		var metricsText bytes.Buffer
// 		for podIdx := 0; podIdx < numPods; podIdx++ {
// 			podName := fmt.Sprintf("test-pod-%d", podIdx)
// 			namespace := fmt.Sprintf("namespace-%d", podIdx%10) // 10 different namespaces
// 			for metricIdx := 0; metricIdx < metricsPerPod; metricIdx++ {
// 				value := float64(random.Random(100, 1000))
// 				fmt.Fprintf(&metricsText, `metric_%d{namespace="%s",pod="%s"} %f %d`+"\n",
// 					metricIdx+1, namespace, podName, value, timestampMs)
// 			}
// 		}
// 		store.saveMetricsText(timestampMs, metricsText.Bytes())
// 	}
// 	store.db.Close()
// }

func approxEqual(a, b int64) bool {
	return math.Abs(float64(a-b)) < 10
}
