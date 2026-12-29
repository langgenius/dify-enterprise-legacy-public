import type { Protocol } from '@/server/api/enterprise'

export type HeaderEntry = {
  key: string
  value: string
}

export type ConfigMode = 'unified' | 'separate'

// Note: headers are managed separately as controlled props, not part of form state
export type EndpointFormValues = {
  endpoint: string
  protocol: Protocol
  compression: string
  timeout: string
  tlsInsecureSkipVerify: boolean
  tlsCaPem: string
  tlsClientKeyPem: string
  tlsClientCertPem: string
  headers: HeaderEntry[]
}

export const PROTOCOL_OPTIONS: Protocol[] = ['HTTP_PROTOBUF', 'HTTP_JSON', 'GRPC']
export const COMPRESSION_OPTIONS = ['gzip', 'none'] as const

// Protocol display labels (based on comments in API definition)
export const PROTOCOL_LABELS: Record<Protocol, string> = {
  HTTP_PROTOBUF: 'http/protobuf',
  HTTP_JSON: 'http/json',
  GRPC: 'grpc',
}

export const DEFAULT_FORM_VALUES: EndpointFormValues = {
  endpoint: '',
  protocol: 'HTTP_PROTOBUF',
  compression: 'gzip',
  timeout: '5s',
  tlsInsecureSkipVerify: false,
  tlsCaPem: '',
  tlsClientKeyPem: '',
  tlsClientCertPem: '',
  headers: [],
}
