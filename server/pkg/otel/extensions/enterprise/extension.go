package enterprise

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/otel/common"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/extension/extensionmiddleware"
)

var (
	_ extensionmiddleware.HTTPClient = (*Ext)(nil)
	_ extensionmiddleware.GRPCClient = (*Ext)(nil)
)

const (
	queueSizeExpireTime  = 5 * time.Minute
	endpointErrorExpire  = 10 * time.Second
	flushDataUsagePeriod = time.Duration(2 * time.Second)
)

type Ext struct {
	redisClient      redis.UniversalClient
	dataTransferChan chan int64
	errorMsgChan     chan string
	queueSizeChan    chan int
	epType           common.SignalType
	logger           *slog.Logger

	backgroundCtx    context.Context
	backgroundCancel context.CancelFunc
	wg               sync.WaitGroup
}

func (e *Ext) Start(ctx context.Context, host component.Host) error {

	e.backgroundCtx, e.backgroundCancel = context.WithCancel(context.Background())

	e.wg.Go(func() { e.flushData() })
	return nil
}

func (e *Ext) flushData() {
	e.logger.Info("starting to flush data")
	ticker := time.NewTicker(flushDataUsagePeriod)
	defer ticker.Stop()

	for {
		accumulator := int64(0)
		queueSize := -1
		errorMsgs := []string{}

		// Collect batch data until timeout or stopped
	batch:
		for {
			select {
			case <-e.backgroundCtx.Done():
				e.logger.Info("background context done, stopping flush data")
				return
			case <-ticker.C:
				break batch
			case dataTransferred := <-e.dataTransferChan:
				accumulator += dataTransferred
			case errorMsg := <-e.errorMsgChan:
				errorMsgs = append(errorMsgs, errorMsg)
			case size := <-e.queueSizeChan:
				queueSize = size
			}
		}

		// Flush collected data to Redis
		if accumulator > 0 || len(errorMsgs) > 0 || queueSize >= 0 {
			e.logger.Info("flushing data", "accumulator", accumulator, "queueSize", queueSize, "errorCount", len(errorMsgs))
		}

		pipe := e.redisClient.Pipeline()
		for _, msg := range errorMsgs {
			pipe.LPush(e.backgroundCtx, GetErrorLogsKey(e.epType), msg)
			pipe.LTrim(e.backgroundCtx, GetErrorLogsKey(e.epType), 0, int64(ErrorLogsMaxLen-1))
		}
		if accumulator > 0 {
			pipe.IncrBy(e.backgroundCtx, GetDataTransferKey(e.epType), accumulator)
		}

		if queueSize >= 0 {
			// since the key is suffix with {instanceName}, we need to expire it after 5 minutes
			// so if the instance is killed, there's no lingering data
			pipe.Set(e.backgroundCtx, GetQueueSizeKey(e.epType), int64(queueSize), queueSizeExpireTime)
		}

		_, err := pipe.Exec(e.backgroundCtx)
		if err != nil {
			e.logger.Error("failed to flush data", "error", err)
		}
	}
}

func (e *Ext) markEndpointAsErr(epType common.SignalType) error {
	ctx := context.Background()
	key := GetEndpointErrorKey(epType)
	err := e.redisClient.Set(ctx, key, "1", endpointErrorExpire).Err()
	if err != nil {
		e.logger.Error("failed to mark endpoint as error", "error", err, "epType", epType)
		return err
	}
	return nil
}

func (e *Ext) Shutdown(ctx context.Context) error {
	if e.backgroundCancel != nil {
		e.backgroundCancel()
	}
	e.wg.Wait()
	return nil
}

func (e *Ext) ReportDataTransferred(dataTransferred int64) error {
	e.dataTransferChan <- dataTransferred
	return nil
}

func (e *Ext) ReportError(path string, statusCode int, body string) error {
	logRecord := LogRecord{
		Ts:         time.Now(),
		Path:       path,
		StatusCode: statusCode,
		Message:    body,
	}

	json, err := json.Marshal(logRecord)
	if err != nil {
		return err
	}
	e.errorMsgChan <- string(json)
	return nil
}

func (e *Ext) ReportQueueSize(size int) error {
	if e.queueSizeChan != nil {
		e.queueSizeChan <- size
	}
	return nil
}
