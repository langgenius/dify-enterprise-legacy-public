import type {
  AppRunnerLogFilter,
  AppRunnerLogSource,
  AppRunnerLogStatus,
} from '@/server/api/appdeploy/v1'
import type { DateRange } from 'react-day-picker'

const millisecondsPerDay = 24 * 60 * 60 * 1000
const presetMilliseconds = {
  '24h': millisecondsPerDay,
  '7d': 7 * millisecondsPerDay,
  '30d': 30 * millisecondsPerDay,
} as const

export const appRunnerLogTimeRangeTypes = ['24h', '7d', '30d', 'custom'] as const
export type AppRunnerLogTimeRangeType = typeof appRunnerLogTimeRangeTypes[number]
type AppRunnerLogPresetTimeRange = Exclude<AppRunnerLogTimeRangeType, 'custom'>

export type AppRunnerLogTimeRange
  = | { type: AppRunnerLogPresetTimeRange }
    | {
      type: 'custom'
      range: DateRange
    }

// The environment picker is single-select but has to say three things, and only
// one of them is an id. A managed environment is always a UUID, so this
// sentinel cannot be mistaken for one.
export const builtInEnvironmentValue = 'built-in'

export type AppRunnerLogFilterValue = {
  timeRange: AppRunnerLogTimeRange
  workspaceId: string
  environmentId: string
  appId: string
  appName: string
  status: AppRunnerLogStatus | undefined
  source: AppRunnerLogSource | undefined
}

export const initialAppRunnerLogFilterValue: AppRunnerLogFilterValue = {
  timeRange: { type: '24h' },
  workspaceId: '',
  environmentId: '',
  appId: '',
  appName: '',
  status: undefined,
  source: undefined,
}

const appRunnerLogsPath = '/dashboard/invocation-logs'
const uuidPattern = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

export function appRunnerLogsHref(appId: string, environmentId?: string) {
  const params = new URLSearchParams({ appId })
  if (environmentId)
    params.set('environmentId', environmentId)
  return `${appRunnerLogsPath}?${params}`
}

export function appRunnerLogFilterValueFrom(params: { get: (name: string) => string | null }): AppRunnerLogFilterValue {
  const appId = params.get('appId') ?? ''
  const environmentId = params.get('environmentId') ?? ''
  return {
    ...initialAppRunnerLogFilterValue,
    appId: uuidPattern.test(appId) ? appId : '',
    environmentId: environmentId === builtInEnvironmentValue || uuidPattern.test(environmentId) ? environmentId : '',
  }
}

export function createDefaultCustomTimeRange(now = new Date()): DateRange {
  return {
    from: new Date(now.getTime() - millisecondsPerDay),
    to: now,
  }
}

function hasCompleteTimeRange(value: DateRange): value is {
  from: Date
  to: Date
} {
  return Boolean(value.from && value.to)
}

export function normalizeSelectedTimeRange(value: DateRange, now = new Date()): DateRange {
  if (!hasCompleteTimeRange(value))
    return value

  const from = new Date(value.from)
  from.setHours(0, 0, 0, 0)
  const selectedUntil = new Date(value.to)
  selectedUntil.setHours(23, 59, 59, 999)
  return {
    from,
    to: selectedUntil > now ? now : selectedUntil,
  }
}

export function isApplicableTimeRange(value: AppRunnerLogTimeRange): boolean {
  return value.type !== 'custom' || hasCompleteTimeRange(value.range)
}

function environmentSelection(
  environmentId: string,
): Pick<AppRunnerLogFilter, 'environmentScope' | 'environmentIds'> {
  if (!environmentId) {
    return {
      environmentScope: 'ENVIRONMENT_SCOPE_ALL',
      environmentIds: [],
    }
  }
  if (environmentId === builtInEnvironmentValue) {
    return {
      environmentScope: 'ENVIRONMENT_SCOPE_BUILT_IN',
      environmentIds: [],
    }
  }
  return {
    environmentScope: 'ENVIRONMENT_SCOPE_MANAGED',
    environmentIds: [environmentId],
  }
}

function selection(value: string) {
  return value ? [value] : []
}

export function toAppRunnerLogFilter(
  value: AppRunnerLogFilterValue,
  environmentManagementEnabled: boolean,
): AppRunnerLogFilter {
  let until = new Date()
  let since: Date
  if (value.timeRange.type === 'custom') {
    if (!hasCompleteTimeRange(value.timeRange.range))
      throw new Error('app runner log time range is incomplete')
    since = value.timeRange.range.from
    until = value.timeRange.range.to
  }
  else {
    since = new Date(until.getTime() - presetMilliseconds[value.timeRange.type])
  }

  return {
    since: since.toISOString(),
    until: until.toISOString(),
    ...environmentSelection(environmentManagementEnabled ? value.environmentId : builtInEnvironmentValue),
    workspaceIds: selection(value.workspaceId),
    appIds: selection(value.appId),
    appName: value.appName.trim() || undefined,
    statuses: value.status ? [value.status] : [],
    sources: value.source ? [value.source] : [],
  }
}
