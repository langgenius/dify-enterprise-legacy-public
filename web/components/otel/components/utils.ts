import { shouldUseHiddenValue } from '@/lib/utils'
import type { OtelExporterEndpoint } from '@/server/api/enterprise'
import type { EndpointFormValues, HeaderEntry } from './types'
import { DEFAULT_FORM_VALUES } from './types'
import { endpointUsesTls } from './scheme'

function headersToEntries(headers: Record<string, string> | undefined): HeaderEntry[] {
  if (!headers || Object.keys(headers).length === 0) {
    return [{
      key: '',
      value: '',
    }]
  }

  return Object.entries(headers).map(([key, value]) => ({
    key,
    value,
  }))
}

function entriesToHeaders(
  entries: HeaderEntry[],
  originalHeaders?: Record<string, string>,
): Record<string, string> | undefined {
  const obj: Record<string, string> = {}
  for (const { key, value } of entries) {
    if (key.trim()) {
      const trimmedKey = key.trim()
      const originalValue = originalHeaders?.[trimmedKey] ?? ''
      obj[trimmedKey] = shouldUseHiddenValue(value, originalValue)
    }
  }
  return Object.keys(obj).length > 0 ? obj : undefined
}

export function endpointToFormValues(endpoint: OtelExporterEndpoint | undefined): EndpointFormValues {
  if (!endpoint)
    return DEFAULT_FORM_VALUES
  return {
    headers: headersToEntries(endpoint.headers),
    endpoint: endpoint.endpoint ?? '',
    protocol: endpoint.protocol ?? 'HTTP_PROTOBUF',
    compression: endpoint.compression ?? 'gzip',
    timeout: endpoint.timeout ?? '5s',
    tlsInsecureSkipVerify: endpoint.tlsInsecureSkipVerify ?? false,
    tlsCaPem: endpoint.tlsCaPem ?? '',
    tlsClientKeyPem: endpoint.tlsClientKeyPem ?? '',
    tlsClientCertPem: endpoint.tlsClientCertPem ?? '',
  }
}

export function formValuesToPayload(
  values: EndpointFormValues,
  enabled: boolean,
  originalEndpoint?: OtelExporterEndpoint,
): OtelExporterEndpoint {
  const usesTls = endpointUsesTls(values.endpoint)
  const tlsClientKeyPem = usesTls
    ? shouldUseHiddenValue(
      values.tlsClientKeyPem || '',
      originalEndpoint?.tlsClientKeyPem || '',
    )
    : undefined
  return {
    endpoint: values.endpoint.trim(),
    protocol: values.protocol || 'HTTP_PROTOBUF',
    compression: values.compression || 'gzip',
    timeout: values.timeout || '5s',
    headers: entriesToHeaders(values.headers, originalEndpoint?.headers),
    tlsInsecure: undefined,
    tlsInsecureSkipVerify: usesTls ? values.tlsInsecureSkipVerify : undefined,
    tlsCaPem: usesTls && !values.tlsInsecureSkipVerify ? (values.tlsCaPem || undefined) : undefined,
    tlsClientKeyPem: usesTls ? (tlsClientKeyPem || undefined) : undefined,
    tlsClientCertPem: usesTls ? (values.tlsClientCertPem || undefined) : undefined,
    enabled,
  }
}
