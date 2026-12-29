import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { otelExporterServiceClient } from '.'
import type { EndpointReply, OtelExporterEndpoint } from '@/server/api/enterprise'

export type { EndpointReply }

const OTEL_QUERY_KEYS = {
  endpoints: ['otelExporterEndpoint'],
  status: ['otelExporterStatus'],
  metricsStatus: ['otelMetricExporterStatus'],
  tracesStatus: ['otelTraceExporterStatus'],
  logsStatus: ['otelLogExporterStatus'],
} as const

// Keep polling while ERROR too: the backend error flag expires after ~10s, so
// the card must refetch to recover to RUNNING on its own.
function shouldPollStatus(status: string | undefined) {
  return status === 'RUNNING' || status === 'ERROR'
}

export function useOtelExporterEndpoints(isInitial: boolean) {
  return useQuery({
    queryKey: OTEL_QUERY_KEYS.endpoints,
    queryFn: () => otelExporterServiceClient.GetOtelExporterEndpoint({}),
    enabled: !isInitial,
  })
}

// Unified status (for unified mode)
export function useOtelExporterStatus() {
  return useQuery({
    queryKey: OTEL_QUERY_KEYS.status,
    queryFn: () => otelExporterServiceClient.GetOtelExporterStatus({}),
    refetchInterval(query) {
      if (shouldPollStatus(query.state.data?.status))
        return 10000
      return undefined
    },
  })
}

// Metrics status (for dedicated mode)
export function useMetricExporterStatus() {
  return useQuery({
    queryKey: OTEL_QUERY_KEYS.metricsStatus,
    queryFn: () => otelExporterServiceClient.GetMetricExporterStatus({}),
    refetchInterval(query) {
      if (shouldPollStatus(query.state.data?.status))
        return 10000
      return undefined
    },
  })
}

// Traces status (for dedicated mode)
export function useTraceExporterStatus() {
  return useQuery({
    queryKey: OTEL_QUERY_KEYS.tracesStatus,
    queryFn: () => otelExporterServiceClient.GetTraceExporterStatus({}),
    refetchInterval(query) {
      if (shouldPollStatus(query.state.data?.status))
        return 10000
      return undefined
    },
  })
}

// Logs status (for dedicated mode)
export function useLogExporterStatus() {
  return useQuery({
    queryKey: OTEL_QUERY_KEYS.logsStatus,
    queryFn: () => otelExporterServiceClient.GetLogExporterStatus({}),
    refetchInterval(query) {
      if (shouldPollStatus(query.state.data?.status))
        return 10000
      return undefined
    },
  })
}

function useInvalidateAll() {
  const queryClient = useQueryClient()
  return () => {
    queryClient.invalidateQueries({ queryKey: OTEL_QUERY_KEYS.endpoints })
    queryClient.invalidateQueries({ queryKey: OTEL_QUERY_KEYS.status })
    queryClient.invalidateQueries({ queryKey: OTEL_QUERY_KEYS.metricsStatus })
    queryClient.invalidateQueries({ queryKey: OTEL_QUERY_KEYS.tracesStatus })
    queryClient.invalidateQueries({ queryKey: OTEL_QUERY_KEYS.logsStatus })
  }
}

// Update both metrics and traces endpoints (sets mode to unified)
export function useUpdateAllEndpoints() {
  const invalidateAll = useInvalidateAll()
  return useMutation({
    mutationKey: ['updateAllEndpoints'],
    mutationFn: (data: OtelExporterEndpoint) =>
      otelExporterServiceClient.UpdateAllEndpoints(data),
    onSuccess: invalidateAll,
  })
}

// Update only metrics endpoint
export function useUpdateMetricsEndpoint() {
  const invalidateAll = useInvalidateAll()
  return useMutation({
    mutationKey: ['updateMetricsEndpoint'],
    mutationFn: (data: OtelExporterEndpoint) =>
      otelExporterServiceClient.UpdateMetricsEndpoint(data),
    onSuccess: invalidateAll,
  })
}

// Update only traces endpoint
export function useUpdateTracesEndpoint() {
  const invalidateAll = useInvalidateAll()
  return useMutation({
    mutationKey: ['updateTracesEndpoint'],
    mutationFn: (data: OtelExporterEndpoint) =>
      otelExporterServiceClient.UpdateTracesEndpoint(data),
    onSuccess: invalidateAll,
  })
}

// Update only logs endpoint
export function useUpdateLogsEndpoint() {
  const invalidateAll = useInvalidateAll()
  return useMutation({
    mutationKey: ['updateLogsEndpoint'],
    mutationFn: (data: OtelExporterEndpoint) =>
      otelExporterServiceClient.UpdateLogsEndpoint(data),
    onSuccess: invalidateAll,
  })
}

// Unified test connection
export function useTestOtelConnection() {
  return useMutation({
    mutationKey: ['testOtelConnection'],
    mutationFn: (data: OtelExporterEndpoint) =>
      otelExporterServiceClient.TestConnection(data),
  })
}

// Test connection for metrics only
export function useTestConnectionForMetrics() {
  return useMutation({
    mutationKey: ['testOtelConnectionMetrics'],
    mutationFn: (data: OtelExporterEndpoint) =>
      otelExporterServiceClient.TestConnectionForMetrics(data),
  })
}

// Test connection for traces only
export function useTestConnectionForTraces() {
  return useMutation({
    mutationKey: ['testOtelConnectionTraces'],
    mutationFn: (data: OtelExporterEndpoint) =>
      otelExporterServiceClient.TestConnectionForTraces(data),
  })
}

// Test connection for logs only
export function useTestConnectionForLogs() {
  return useMutation({
    mutationKey: ['testOtelConnectionLogs'],
    mutationFn: (data: OtelExporterEndpoint) =>
      otelExporterServiceClient.TestConnectionForLogs(data),
  })
}

// Toggle all endpoints (unified mode)
export function useToggleAllEndpoints() {
  const invalidateAll = useInvalidateAll()
  return useMutation({
    mutationKey: ['toggleAllEndpoints'],
    mutationFn: (enabled: boolean) =>
      otelExporterServiceClient.ToggleAllEndpoints({ enabled }),
    onSuccess: invalidateAll,
  })
}

// Toggle metrics endpoint only
export function useToggleMetricsEndpoint() {
  const invalidateAll = useInvalidateAll()
  return useMutation({
    mutationKey: ['toggleMetricsEndpoint'],
    mutationFn: (enabled: boolean) =>
      otelExporterServiceClient.ToggleMetricsEndpoint({ enabled }),
    onSuccess: invalidateAll,
  })
}

// Toggle traces endpoint only
export function useToggleTracesEndpoint() {
  const invalidateAll = useInvalidateAll()
  return useMutation({
    mutationKey: ['toggleTracesEndpoint'],
    mutationFn: (enabled: boolean) =>
      otelExporterServiceClient.ToggleTracesEndpoint({ enabled }),
    onSuccess: invalidateAll,
  })
}

// Toggle logs endpoint only
export function useToggleLogsEndpoint() {
  const invalidateAll = useInvalidateAll()
  return useMutation({
    mutationKey: ['toggleLogsEndpoint'],
    mutationFn: (enabled: boolean) =>
      otelExporterServiceClient.ToggleLogsEndpoint({ enabled }),
    onSuccess: invalidateAll,
  })
}
