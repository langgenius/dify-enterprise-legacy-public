package service

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"maps"
	"slices"
	"strings"
	"time"

	"log/slog"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/lock"
	"github.com/langgenius/dify-enterprise/pkg/otel/common"
	"github.com/langgenius/dify-enterprise/pkg/otel/extensions/enterprise"
	"github.com/langgenius/dify-enterprise/pkg/otel/probe"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/langgenius/dify-enterprise/pkg/util/redact"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	goredis "github.com/redis/go-redis/v9"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	UPDATE_ENDPOINT_LOCK_KEY = "enterprise:otel:update_endpoint_lock"
	UPDATE_ENDPOINT_LOCK_TTL = 60 * time.Second
)

var (
	ErrorFailedToAcquireLock = errors.NewInternalError("failed to acquire lock")
)

func endpointModeToProto(mode sysconf.EndpointMode) v1.EndpointMode {
	switch mode {
	case sysconf.EndpointModeUnified:
		return v1.EndpointMode_OTEL_ENDPOINT_MODE_UNIFIED
	case sysconf.EndpointModeDedicated:
		return v1.EndpointMode_OTEL_ENDPOINT_MODE_DEDICATED
	default:
		return v1.EndpointMode_OTEL_ENDPOINT_MODE_DEDICATED
	}
}

// endpointToProto converts a sysconf endpoint to the protobuf representation.
func endpointToProto(e *sysconf.OtelExporterEndpoint) *v1.OtelExporterEndpoint {
	var protocol v1.Protocol
	switch e.Protocol {
	case sysconf.ExporterProtocolHttpProtobuf:
		protocol = v1.Protocol_HTTP_PROTOBUF
	case sysconf.ExporterProtocolHttpJson:
		protocol = v1.Protocol_HTTP_JSON
	case sysconf.ExporterProtocolGrpc:
		protocol = v1.Protocol_GRPC
	}
	headers := make(map[string]string, len(e.Headers))
	for k := range e.Headers {
		headers[k] = redact.RedactedOutput
	}
	ret := &v1.OtelExporterEndpoint{
		Endpoint:              e.Endpoint,
		Compression:           e.Compression,
		Protocol:              protocol,
		Timeout:               durationpb.New(e.Timeout),
		Headers:               headers,
		TlsCaPem:              e.TLS.CAPem,
		TlsInsecure:           sysconf.IsPlaintextEndpoint(e.Endpoint),
		TlsClientCertPem:      e.TLS.ClientCertPem,
		TlsClientKeyPem:       redact.RedactedOutput,
		TlsInsecureSkipVerify: e.TLS.InsecureSkipVerify,
		Enabled:               e.Enabled,
	}
	return ret
}

// updateEndpointFromProto updates a sysconf endpoint from the protobuf request.
func updateEndpointFromProto(dst *sysconf.OtelExporterEndpoint, src *v1.OtelExporterEndpoint) error {
	switch src.Protocol {
	case v1.Protocol_HTTP_PROTOBUF:
		dst.Protocol = sysconf.ExporterProtocolHttpProtobuf
	case v1.Protocol_HTTP_JSON:
		dst.Protocol = sysconf.ExporterProtocolHttpJson
	case v1.Protocol_GRPC:
		dst.Protocol = sysconf.ExporterProtocolGrpc
	}

	dst.Endpoint = src.Endpoint
	dst.Compression = src.Compression
	dst.Timeout = src.Timeout.AsDuration()

	dst.TLS.CAPem = src.TlsCaPem
	// TlsInsecure is deprecated — transport security derives from the URL
	// scheme. Inbound value ignored to preserve scheme as single source of
	// truth, even when legacy frontends keep sending the field.
	dst.TLS.Insecure = false
	dst.TLS.ClientCertPem = src.TlsClientCertPem
	dst.TLS.ClientKeyPem = redact.HiddenJudgement(src.TlsClientKeyPem, dst.TLS.ClientKeyPem)
	dst.TLS.InsecureSkipVerify = src.TlsInsecureSkipVerify
	dst.Enabled = src.Enabled
	if dst.Headers == nil {
		dst.Headers = make(map[string]string)
	}
	for k, v := range src.Headers {
		oldValue, ok := dst.Headers[k]
		if !ok {
			if redact.IsRedacted(v) {
				continue
			}
			// new value
			dst.Headers[k] = v
			continue
		}
		dst.Headers[k] = redact.HiddenJudgement(v, oldValue)
	}
	for k := range dst.Headers {
		if _, ok := src.Headers[k]; !ok {
			// old value
			delete(dst.Headers, k)
		}
	}

	// we treat empty endpoint as disabled and bypass validation
	if dst.Endpoint == "" {
		dst.Enabled = false
	}

	if err := dst.Validate(); err != nil {
		return errors.ErrorInvalidEndpoint(err.Error())
	}
	return nil
}

type OtelExporterService struct {
	v1.UnimplementedOtelExporterServiceServer
	redis  *redisutil.DifyRedis
	suc    sysconf.SysConfigRepo
	logger *slog.Logger
	lock   *lock.SpinningDLock
}

func NewOtelExporterService(
	suc sysconf.SysConfigRepo,
	redis *redisutil.DifyRedis,
	logger *slog.Logger,
) (*OtelExporterService, error) {
	l, err := lock.NewRedisDLockWithClient(redis.Client())
	if err != nil {
		return nil, err
	}
	spinningLock := lock.NewSpinningDLock(l)
	return &OtelExporterService{suc: suc, redis: redis, logger: logger, lock: spinningLock}, nil
}

func (s *OtelExporterService) GetOtelExporterEndpoint(ctx context.Context, req *emptypb.Empty) (*v1.EndpointReply, error) {
	config, err := sysconf.GetOrDefaultOtelExporterEndpoint(ctx, s.suc)
	if err != nil {
		return nil, err
	}
	return &v1.EndpointReply{
		Mode:            endpointModeToProto(config.Mode),
		MetricsEndpoint: endpointToProto(&config.MetricsEndpoint),
		TracesEndpoint:  endpointToProto(&config.TracesEndpoint),
		LogsEndpoint:    endpointToProto(&config.LogsEndpoint),
	}, nil
}

func (s *OtelExporterService) UpdateMetricsEndpoint(ctx context.Context, req *v1.OtelExporterEndpoint) (*emptypb.Empty, error) {
	err := s.lock.WithLock(ctx, UPDATE_ENDPOINT_LOCK_KEY, UPDATE_ENDPOINT_LOCK_TTL, UPDATE_ENDPOINT_LOCK_TTL, func() error {
		existing, err := sysconf.GetOrDefaultOtelExporterEndpoint(ctx, s.suc)
		if err != nil {
			return err
		}
		starting := !existing.MetricsEndpoint.Enabled && req.Enabled
		existing.Mode = sysconf.EndpointModeDedicated
		if err := updateEndpointFromProto(&existing.MetricsEndpoint, req); err != nil {
			return err
		}
		if err := sysconf.SetOtelExporterEndpoint(ctx, s.suc, existing); err != nil {
			return err
		}
		if starting {
			if err := s.resetRedisKeys(ctx, s.redis, common.SignalTypeMetric); err != nil {
				s.logger.Error("failed to reset redis keys", "error", err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

func (s *OtelExporterService) UpdateTracesEndpoint(ctx context.Context, req *v1.OtelExporterEndpoint) (*emptypb.Empty, error) {

	err := s.lock.WithLock(ctx, UPDATE_ENDPOINT_LOCK_KEY, UPDATE_ENDPOINT_LOCK_TTL, UPDATE_ENDPOINT_LOCK_TTL, func() error {
		existing, err := sysconf.GetOrDefaultOtelExporterEndpoint(ctx, s.suc)
		if err != nil {
			return err
		}

		starting := !existing.TracesEndpoint.Enabled && req.Enabled
		existing.Mode = sysconf.EndpointModeDedicated
		if err := updateEndpointFromProto(&existing.TracesEndpoint, req); err != nil {
			return err
		}

		if err := sysconf.SetOtelExporterEndpoint(ctx, s.suc, existing); err != nil {
			return err
		}

		if starting {
			if err := s.resetRedisKeys(ctx, s.redis, common.SignalTypeTrace); err != nil {
				s.logger.Error("failed to reset redis keys", "error", err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *OtelExporterService) UpdateLogsEndpoint(ctx context.Context, req *v1.OtelExporterEndpoint) (*emptypb.Empty, error) {
	err := s.lock.WithLock(ctx, UPDATE_ENDPOINT_LOCK_KEY, UPDATE_ENDPOINT_LOCK_TTL, UPDATE_ENDPOINT_LOCK_TTL, func() error {
		existing, err := sysconf.GetOrDefaultOtelExporterEndpoint(ctx, s.suc)
		if err != nil {
			return err
		}

		starting := !existing.LogsEndpoint.Enabled && req.Enabled
		existing.Mode = sysconf.EndpointModeDedicated
		if err := updateEndpointFromProto(&existing.LogsEndpoint, req); err != nil {
			return err
		}

		if err := sysconf.SetOtelExporterEndpoint(ctx, s.suc, existing); err != nil {
			return err
		}

		if starting {
			if err := s.resetRedisKeys(ctx, s.redis, common.SignalTypeLog); err != nil {
				s.logger.Error("failed to reset redis keys", "error", err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func cloneExporterEndpoint(src *sysconf.OtelExporterEndpoint) sysconf.OtelExporterEndpoint {
	out := *src
	out.Headers = maps.Clone(src.Headers)
	out.HttpExtra = maps.Clone(src.HttpExtra)
	out.GrpcExtra = maps.Clone(src.GrpcExtra)
	return out
}

func resolveUnifiedEndpointFromProto(existing *sysconf.OtelConfig, req *v1.OtelExporterEndpoint) (sysconf.OtelExporterEndpoint, error) {
	// UnifiedForm populates its initial values from MetricsEndpoint in
	// GetOtelExporterEndpoint, so resolve redacted placeholders against
	// MetricsEndpoint and mirror the resolved config to all three signals.
	resolved := cloneExporterEndpoint(&existing.MetricsEndpoint)
	if err := updateEndpointFromProto(&resolved, req); err != nil {
		return sysconf.OtelExporterEndpoint{}, err
	}
	return resolved, nil
}

func (s *OtelExporterService) UpdateAllEndpoints(ctx context.Context, req *v1.OtelExporterEndpoint) (*emptypb.Empty, error) {
	err := s.lock.WithLock(ctx, UPDATE_ENDPOINT_LOCK_KEY, UPDATE_ENDPOINT_LOCK_TTL, UPDATE_ENDPOINT_LOCK_TTL, func() error {
		existing, err := sysconf.GetOrDefaultOtelExporterEndpoint(ctx, s.suc)
		if err != nil {
			return err
		}
		traceStarting := !existing.TracesEndpoint.Enabled && req.Enabled
		metricStarting := !existing.MetricsEndpoint.Enabled && req.Enabled
		logStarting := !existing.LogsEndpoint.Enabled && req.Enabled

		resolved, err := resolveUnifiedEndpointFromProto(existing, req)
		if err != nil {
			return err
		}
		existing.MetricsEndpoint = cloneExporterEndpoint(&resolved)
		existing.TracesEndpoint = cloneExporterEndpoint(&resolved)
		existing.LogsEndpoint = cloneExporterEndpoint(&resolved)
		existing.Mode = sysconf.EndpointModeUnified
		if err := sysconf.SetOtelExporterEndpoint(ctx, s.suc, existing); err != nil {
			return err
		}
		if metricStarting {
			if err := s.resetRedisKeys(ctx, s.redis, common.SignalTypeMetric); err != nil {
				s.logger.Error("failed to reset redis keys", "error", err)
			}
		}
		if traceStarting {
			if err := s.resetRedisKeys(ctx, s.redis, common.SignalTypeTrace); err != nil {
				s.logger.Error("failed to reset redis keys", "error", err)
			}
		}
		if logStarting {
			if err := s.resetRedisKeys(ctx, s.redis, common.SignalTypeLog); err != nil {
				s.logger.Error("failed to reset redis keys", "error", err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

func (s *OtelExporterService) resetRedisKeys(ctx context.Context, redis *redisutil.DifyRedis, epType common.SignalType) error {
	// clean logs and data transferred
	if err := redis.Client().Del(ctx, enterprise.GetErrorLogsKey(epType)).Err(); err != nil {
		return err
	}
	if err := redis.Client().Del(ctx, enterprise.GetDataTransferKey(epType)).Err(); err != nil {
		return err
	}
	if err := redis.Client().Del(ctx, enterprise.GetEndpointErrorKey(epType)).Err(); err != nil {
		return err
	}

	keys, err := redis.Client().Keys(ctx, enterprise.GetQueueSizeKeyPrefix(epType)+":*").Result()
	if err != nil {
		return err
	}
	for _, key := range keys {
		if err := redis.Client().Del(ctx, key).Err(); err != nil {
			return err
		}
	}
	return nil
}

func probeSingleSignal(ctx context.Context, ep *sysconf.OtelExporterEndpoint, signal common.SignalType) (*v1.TestConnectionReply, error) {
	cfg, err := probe.NewProbeConfigFromEndpointConfig(ep)
	if err != nil {
		return nil, err
	}
	cfg.Signals = []common.SignalType{signal}
	if _, err := probe.Probe(ctx, cfg); err != nil {
		return &v1.TestConnectionReply{
			Success: false,
			Error:   err.Error(),
		}, nil
	}
	return &v1.TestConnectionReply{
		Success: true,
		Error:   "",
	}, nil
}

func (s *OtelExporterService) TestConnection(ctx context.Context, req *v1.OtelExporterEndpoint) (*v1.TestConnectionReply, error) {
	if !req.Enabled {
		return &v1.TestConnectionReply{
			Success: true,
			Error:   "Endpoint is disabled, skipping test",
		}, nil
	}
	existing, err := sysconf.GetOrDefaultOtelExporterEndpoint(ctx, s.suc)
	if err != nil {
		return nil, err
	}
	resolved, err := resolveUnifiedEndpointFromProto(existing, req)
	if err != nil {
		return nil, err
	}
	traceResult, err := probeSingleSignal(ctx, &resolved, common.SignalTypeTrace)
	if err != nil {
		return nil, err
	}
	metricResult, err := probeSingleSignal(ctx, &resolved, common.SignalTypeMetric)
	if err != nil {
		return nil, err
	}
	logResult, err := probeSingleSignal(ctx, &resolved, common.SignalTypeLog)
	if err != nil {
		return nil, err
	}
	if !traceResult.Success || !metricResult.Success || !logResult.Success {
		errMsg := ""
		if !traceResult.Success {
			errMsg += "[traces] " + traceResult.Error + "\n"
		}
		if !metricResult.Success {
			errMsg += "[metrics] " + metricResult.Error + "\n"
		}
		if !logResult.Success {
			errMsg += "[logs] " + logResult.Error + "\n"
		}
		return &v1.TestConnectionReply{
			Success: false,
			Error:   errMsg,
		}, nil
	}
	return &v1.TestConnectionReply{
		Success: true,
		Error:   "",
	}, nil
}

func (s *OtelExporterService) TestConnectionForMetrics(ctx context.Context, req *v1.OtelExporterEndpoint) (*v1.TestConnectionReply, error) {
	existing, err := sysconf.GetOrDefaultOtelExporterEndpoint(ctx, s.suc)
	if err != nil {
		return nil, err
	}
	if err := updateEndpointFromProto(&existing.MetricsEndpoint, req); err != nil {
		return nil, err
	}
	cfg, err := probe.NewProbeConfigFromEndpointConfig(&existing.MetricsEndpoint)
	if err != nil {
		return nil, err
	}
	cfg.Signals = []common.SignalType{common.SignalTypeMetric}
	_, err = probe.Probe(ctx, cfg)
	if err != nil {
		return &v1.TestConnectionReply{
			Success: false,
			Error:   err.Error(),
		}, nil
	}
	return &v1.TestConnectionReply{
		Success: true,
		Error:   "",
	}, nil
}

func (s *OtelExporterService) TestConnectionForTraces(ctx context.Context, req *v1.OtelExporterEndpoint) (*v1.TestConnectionReply, error) {
	existing, err := sysconf.GetOrDefaultOtelExporterEndpoint(ctx, s.suc)
	if err != nil {
		return nil, err
	}
	if err := updateEndpointFromProto(&existing.TracesEndpoint, req); err != nil {
		return nil, err
	}
	cfg, err := probe.NewProbeConfigFromEndpointConfig(&existing.TracesEndpoint)
	if err != nil {
		return nil, err
	}
	cfg.Signals = []common.SignalType{common.SignalTypeTrace}
	_, err = probe.Probe(ctx, cfg)
	if err != nil {
		return &v1.TestConnectionReply{
			Success: false,
			Error:   err.Error(),
		}, nil
	}
	return &v1.TestConnectionReply{
		Success: true,
		Error:   "",
	}, nil
}

func (s *OtelExporterService) TestConnectionForLogs(ctx context.Context, req *v1.OtelExporterEndpoint) (*v1.TestConnectionReply, error) {
	existing, err := sysconf.GetOrDefaultOtelExporterEndpoint(ctx, s.suc)
	if err != nil {
		return nil, err
	}
	if err := updateEndpointFromProto(&existing.LogsEndpoint, req); err != nil {
		return nil, err
	}
	cfg, err := probe.NewProbeConfigFromEndpointConfig(&existing.LogsEndpoint)
	if err != nil {
		return nil, err
	}
	cfg.Signals = []common.SignalType{common.SignalTypeLog}
	_, err = probe.Probe(ctx, cfg)
	if err != nil {
		return &v1.TestConnectionReply{
			Success: false,
			Error:   err.Error(),
		}, nil
	}
	return &v1.TestConnectionReply{
		Success: true,
		Error:   "",
	}, nil
}

func (s *OtelExporterService) GetMetricExporterStatus(ctx context.Context, req *emptypb.Empty) (*v1.OtelExporterStatusReply, error) {
	return s.getStatusByMode(ctx, s.redis, common.SignalTypeMetric)
}

func (s *OtelExporterService) GetLogExporterStatus(ctx context.Context, req *emptypb.Empty) (*v1.OtelExporterStatusReply, error) {
	return s.getStatusByMode(ctx, s.redis, common.SignalTypeLog)
}

func (s *OtelExporterService) getStatusByMode(ctx context.Context, redis *redisutil.DifyRedis, epType common.SignalType) (*v1.OtelExporterStatusReply, error) {
	bytesPushed, err := redis.Client().Get(ctx, enterprise.GetDataTransferKey(epType)).Int64()
	if err != nil {
		if !stderrors.Is(err, goredis.Nil) {
			s.logger.Error("failed to get data transferred", "error", err)
		}
		bytesPushed = 0
	}
	logs, err := redis.Client().LRange(ctx, enterprise.GetErrorLogsKey(epType), 0, -1).Result()
	if err != nil {
		s.logger.Error("failed to get error logs", "error", err)
		logs = []string{}
	}
	slices.Reverse(logs)
	logsStr := strings.Join(logs, "\n")

	conf, err := sysconf.GetOrDefaultOtelExporterEndpoint(ctx, s.suc)
	if err != nil {
		return nil, err
	}

	status := v1.EndpointStatus_RUNNING
	switch epType {
	case common.SignalTypeMetric:
		if !isConfiguredAndEnabled(&conf.MetricsEndpoint) {
			status = v1.EndpointStatus_STOPPED
		}
	case common.SignalTypeTrace:
		if !isConfiguredAndEnabled(&conf.TracesEndpoint) {
			status = v1.EndpointStatus_STOPPED
		}
	case common.SignalTypeLog:
		if !isConfiguredAndEnabled(&conf.LogsEndpoint) {
			status = v1.EndpointStatus_STOPPED
		}
	}

	// get all queue size keys
	// then sum up the values
	queueSizeKeys, err := redis.Client().Keys(ctx, enterprise.GetQueueSizeKeyPrefix(epType)+":*").Result()
	if err != nil {
		s.logger.Error("failed to get queue size keys", "error", err)
		queueSizeKeys = []string{}
	}
	queueSize := 0
	for _, key := range queueSizeKeys {
		queueSizeValue, err := redis.Client().Get(ctx, key).Int64()
		if err != nil {
			if !stderrors.Is(err, goredis.Nil) {
				s.logger.Error("failed to get queue size", "error", err)
			}
			continue
		}
		queueSize += int(queueSizeValue)
	}

	// Check if endpoint has error flag set (unhealthy if key exists)
	if status != v1.EndpointStatus_STOPPED {
		hasError, err := redis.Client().Exists(ctx, enterprise.GetEndpointErrorKey(epType)).Result()
		if err != nil {
			s.logger.Error("failed to check endpoint error flag", "error", err)
		} else if hasError > 0 {
			status = v1.EndpointStatus_ERROR
		}
	}

	return &v1.OtelExporterStatusReply{
		ConnectedAt:  s.getConnectedAt(ctx, status),
		BytesPushed:  bytesPushed,
		ItemsInQueue: int64(queueSize),
		Logs:         logsStr,
		Status:       status,
	}, nil
}

func (s *OtelExporterService) GetTraceExporterStatus(ctx context.Context, req *emptypb.Empty) (*v1.OtelExporterStatusReply, error) {
	return s.getStatusByMode(ctx, s.redis, common.SignalTypeTrace)
}

func mergeLogLines(logGroups ...string) string {
	var lines []string
	for _, group := range logGroups {
		lines = append(lines, strings.Split(group, "\n")...)
	}
	logRecords := []enterprise.LogRecord{}
	for _, line := range lines {
		if line == "" {
			continue
		}
		var logRecord enterprise.LogRecord
		err := json.Unmarshal([]byte(line), &logRecord)
		if err != nil {
			continue
		}
		logRecords = append(logRecords, logRecord)
	}
	slices.SortFunc(logRecords, func(a, b enterprise.LogRecord) int {
		return a.Ts.Compare(b.Ts)
	})
	logs := []string{}
	for _, logRecord := range logRecords {
		logs = append(logs, logRecord.Json())
	}
	return strings.Join(logs, "\n")
}

func (s *OtelExporterService) getConnectedAt(ctx context.Context, status v1.EndpointStatus) *timestamppb.Timestamp {
	updatedAt, err := sysconf.LastUpdateAt(ctx, s.suc, sysconf.OTEL_EXPORTER_ENDPOINT)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to get connected at for otel exporter", "error", err)
		return nil
	}

	if status == v1.EndpointStatus_STOPPED {
		return nil
	}
	return timestamppb.New(updatedAt)
}

func aggregateEndpointStatus(statuses ...v1.EndpointStatus) v1.EndpointStatus {
	hasRunning := false
	for _, st := range statuses {
		if st == v1.EndpointStatus_ERROR {
			return v1.EndpointStatus_ERROR
		}
		if st == v1.EndpointStatus_RUNNING {
			hasRunning = true
		}
	}
	if hasRunning {
		return v1.EndpointStatus_RUNNING
	}
	return v1.EndpointStatus_STOPPED
}

func (s *OtelExporterService) GetOtelExporterStatus(ctx context.Context, req *emptypb.Empty) (*v1.OtelExporterStatusReply, error) {
	traceStatus, err := s.GetTraceExporterStatus(ctx, req)
	if err != nil {
		return nil, err
	}
	metricStatus, err := s.GetMetricExporterStatus(ctx, req)
	if err != nil {
		return nil, err
	}
	logStatus, err := s.GetLogExporterStatus(ctx, req)
	if err != nil {
		return nil, err
	}
	unifiedStatus := aggregateEndpointStatus(traceStatus.Status, metricStatus.Status, logStatus.Status)
	return &v1.OtelExporterStatusReply{
		Status:       unifiedStatus,
		ConnectedAt:  s.getConnectedAt(ctx, unifiedStatus),
		BytesPushed:  traceStatus.BytesPushed + metricStatus.BytesPushed + logStatus.BytesPushed,
		ItemsInQueue: traceStatus.ItemsInQueue + metricStatus.ItemsInQueue + logStatus.ItemsInQueue,
		Logs:         mergeLogLines(traceStatus.Logs, metricStatus.Logs, logStatus.Logs),
	}, nil
}

func isConfiguredAndEnabled(ep *sysconf.OtelExporterEndpoint) bool {
	return ep != nil && ep.Enabled && strings.TrimSpace(ep.Endpoint) != ""
}

func validateToggleTarget(ep *sysconf.OtelExporterEndpoint, enabled bool) error {
	if !enabled {
		ep.Enabled = false
		return nil
	}
	if strings.TrimSpace(ep.Endpoint) == "" {
		return errors.ErrorInvalidEndpoint("endpoint URL is not configured")
	}
	ep.Enabled = true
	if err := ep.Validate(); err != nil {
		return errors.ErrorInvalidEndpoint(err.Error())
	}
	return nil
}

func (s *OtelExporterService) ToggleMetricsEndpoint(ctx context.Context, req *v1.ToggleEndpointRequest) (*emptypb.Empty, error) {
	err := s.lock.WithLock(ctx, UPDATE_ENDPOINT_LOCK_KEY, UPDATE_ENDPOINT_LOCK_TTL, UPDATE_ENDPOINT_LOCK_TTL, func() error {
		existing, err := sysconf.GetOrDefaultOtelExporterEndpoint(ctx, s.suc)
		if err != nil {
			return err
		}

		starting := !isConfiguredAndEnabled(&existing.MetricsEndpoint) && req.Enabled
		if err := validateToggleTarget(&existing.MetricsEndpoint, req.Enabled); err != nil {
			return err
		}

		if err := sysconf.SetOtelExporterEndpoint(ctx, s.suc, existing); err != nil {
			return err
		}

		if starting {
			if err := s.resetRedisKeys(ctx, s.redis, common.SignalTypeMetric); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *OtelExporterService) ToggleTracesEndpoint(ctx context.Context, req *v1.ToggleEndpointRequest) (*emptypb.Empty, error) {
	err := s.lock.WithLock(ctx, UPDATE_ENDPOINT_LOCK_KEY, UPDATE_ENDPOINT_LOCK_TTL, UPDATE_ENDPOINT_LOCK_TTL, func() error {
		existing, err := sysconf.GetOrDefaultOtelExporterEndpoint(ctx, s.suc)
		if err != nil {
			return err
		}

		starting := !isConfiguredAndEnabled(&existing.TracesEndpoint) && req.Enabled
		if err := validateToggleTarget(&existing.TracesEndpoint, req.Enabled); err != nil {
			return err
		}

		if err := sysconf.SetOtelExporterEndpoint(ctx, s.suc, existing); err != nil {
			return err
		}

		if starting {
			if err := s.resetRedisKeys(ctx, s.redis, common.SignalTypeTrace); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *OtelExporterService) ToggleLogsEndpoint(ctx context.Context, req *v1.ToggleEndpointRequest) (*emptypb.Empty, error) {
	err := s.lock.WithLock(ctx, UPDATE_ENDPOINT_LOCK_KEY, UPDATE_ENDPOINT_LOCK_TTL, UPDATE_ENDPOINT_LOCK_TTL, func() error {
		existing, err := sysconf.GetOrDefaultOtelExporterEndpoint(ctx, s.suc)
		if err != nil {
			return err
		}

		starting := !isConfiguredAndEnabled(&existing.LogsEndpoint) && req.Enabled
		if err := validateToggleTarget(&existing.LogsEndpoint, req.Enabled); err != nil {
			return err
		}

		if err := sysconf.SetOtelExporterEndpoint(ctx, s.suc, existing); err != nil {
			return err
		}

		if starting {
			if err := s.resetRedisKeys(ctx, s.redis, common.SignalTypeLog); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *OtelExporterService) ToggleAllEndpoints(ctx context.Context, req *v1.ToggleEndpointRequest) (*emptypb.Empty, error) {
	err := s.lock.WithLock(ctx, UPDATE_ENDPOINT_LOCK_KEY, UPDATE_ENDPOINT_LOCK_TTL, UPDATE_ENDPOINT_LOCK_TTL, func() error {
		existing, err := sysconf.GetOrDefaultOtelExporterEndpoint(ctx, s.suc)
		if err != nil {
			return err
		}

		traceStarting := !isConfiguredAndEnabled(&existing.TracesEndpoint) && req.Enabled
		metricStarting := !isConfiguredAndEnabled(&existing.MetricsEndpoint) && req.Enabled
		logStarting := !isConfiguredAndEnabled(&existing.LogsEndpoint) && req.Enabled

		if err := validateToggleTarget(&existing.MetricsEndpoint, req.Enabled); err != nil {
			return err
		}
		if err := validateToggleTarget(&existing.TracesEndpoint, req.Enabled); err != nil {
			return err
		}
		if err := validateToggleTarget(&existing.LogsEndpoint, req.Enabled); err != nil {
			return err
		}

		if err := sysconf.SetOtelExporterEndpoint(ctx, s.suc, existing); err != nil {
			return err
		}

		if metricStarting {
			if err := s.resetRedisKeys(ctx, s.redis, common.SignalTypeMetric); err != nil {
				return err
			}
		}
		if traceStarting {
			if err := s.resetRedisKeys(ctx, s.redis, common.SignalTypeTrace); err != nil {
				return err
			}
		}
		if logStarting {
			if err := s.resetRedisKeys(ctx, s.redis, common.SignalTypeLog); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
