import { DatasetAttr } from '@/types/common'

function getEnvOrDatasetValue(envKey: string, attr: DatasetAttr, fallback?: string) {
  const envValue = process.env[envKey]
  if (envValue)
    return envValue
  const attrValue = globalThis.document?.body?.getAttribute(attr)
  if (attrValue)
    return attrValue
  return fallback
}

export default function getApiPrefix() {
  return getEnvOrDatasetValue('NEXT_PUBLIC_API_PREFIX', DatasetAttr.API_PREFIX, 'http://localhost:8082')
}

export function getReleaseVersion() {
  return getEnvOrDatasetValue('NEXT_PUBLIC_RELEASE_VERSION', DatasetAttr.RELEASE_VERSION, 'local-dev')
}

export function getAuditLogMaxSearchInterval() {
  const value = getEnvOrDatasetValue('NEXT_PUBLIC_AUDIT_LOG_MAX_SEARCH_INTERVAL', DatasetAttr.AUDIT_LOG_MAX_SEARCH_INTERVAL, '0')
  return Number.parseInt(value!, 10)
}

export function getMarketplaceApiPrefix() {
  return getEnvOrDatasetValue('NEXT_PUBLIC_MARKETPLACE_API_PREFIX', DatasetAttr.MARKETPLACE_API_PREFIX)
}

export function getMarketplaceEnabled() {
  return getEnvOrDatasetValue('NEXT_PUBLIC_MARKETPLACE_ENABLED', DatasetAttr.MARKETPLACE_ENABLED, 'true') === 'true'
}

export function getResourceGroupEnabled() {
  return getEnvOrDatasetValue('NEXT_PUBLIC_RESOURCE_GROUP_ENABLED', DatasetAttr.RESOURCE_GROUP_ENABLED, 'false') === 'true'
}

export function isRBACDisabled() {
  const enabled = getEnvOrDatasetValue('RBAC_ENABLED', DatasetAttr.RBAC_ENABLED)
  return enabled !== undefined && ['0', 'f', 'false', 'off', 'no', 'n'].includes(enabled.toLowerCase())
}
