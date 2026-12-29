'use client'

import { X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import Combobox from '@/components/base/combobox'
import { Button } from '@/components/ui/button'
import DateRangePicker from '@/components/ui/date-range-picker'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import type { AppRunnerLogFilterValue } from './filter-value'
import {
  appRunnerLogTimeRangeTypes,
  builtInEnvironmentValue,
  createDefaultCustomTimeRange,
  normalizeSelectedTimeRange,
} from './filter-value'
import type { AppRunnerLogTimeRangeType } from './filter-value'
import {
  appRunnerLogSourceLabelKeys,
  appRunnerLogSources,
} from './source-presentation'
import type {
  AppRunnerLogSource,
  AppRunnerLogStatus,
} from '@/server/api/appdeploy/v1'

const allValues = 'all'

const appRunnerLogStatuses = [
  'APP_RUNNER_LOG_STATUS_RUNNING',
  'APP_RUNNER_LOG_STATUS_SUCCEEDED',
  'APP_RUNNER_LOG_STATUS_FAILED',
  'APP_RUNNER_LOG_STATUS_PARTIAL_SUCCEEDED',
  'APP_RUNNER_LOG_STATUS_STOPPED',
  'APP_RUNNER_LOG_STATUS_PAUSED',
] as const satisfies readonly AppRunnerLogStatus[]

const timeRangeLabelKeys = {
  '24h': 'filter.last24Hours',
  '7d': 'filter.last7Days',
  '30d': 'filter.last30Days',
  'custom': 'filter.customRange',
} as const satisfies Record<AppRunnerLogTimeRangeType, string>

const statusLabelKeys = {
  APP_RUNNER_LOG_STATUS_RUNNING: 'status.running',
  APP_RUNNER_LOG_STATUS_SUCCEEDED: 'status.succeeded',
  APP_RUNNER_LOG_STATUS_FAILED: 'status.failed',
  APP_RUNNER_LOG_STATUS_PARTIAL_SUCCEEDED: 'status.partialSucceeded',
  APP_RUNNER_LOG_STATUS_STOPPED: 'status.stopped',
  APP_RUNNER_LOG_STATUS_PAUSED: 'status.paused',
} as const satisfies Record<typeof appRunnerLogStatuses[number], string>

type FilterOption = {
  label: string
  value: string
}

type AppRunnerLogFilterOptions = {
  items: FilterOption[]
  search: string
  loading: boolean
  loadingMore: boolean
  hasMore: boolean
  onSearchChange: (value: string) => void
  onLoadMore: () => void
}

type AppRunnerLogFiltersProps = {
  value: AppRunnerLogFilterValue
  appLabel?: string
  workspaces: AppRunnerLogFilterOptions
  environments: AppRunnerLogFilterOptions
  environmentManagementEnabled: boolean
  onChange: (value: AppRunnerLogFilterValue) => void
  onReset: () => void
}

export function AppRunnerLogFilters({
  value,
  appLabel,
  workspaces,
  environments,
  environmentManagementEnabled,
  onChange,
  onReset,
}: AppRunnerLogFiltersProps) {
  const { t } = useTranslation('appRunnerLogs')
  const update = <K extends keyof AppRunnerLogFilterValue>(
    key: K,
    nextValue: AppRunnerLogFilterValue[K],
  ) => onChange({
    ...value,
    [key]: nextValue,
  })

  const environmentOptions = [
    {
      value: allValues,
      label: t('filter.allEnvironments'),
    },
    {
      value: builtInEnvironmentValue,
      label: t('filter.builtInEnvironment'),
    },
    ...environments.items,
  ]
  const workspaceOptions = [
    {
      value: allValues,
      label: t('filter.allWorkspaces'),
    },
    ...workspaces.items,
  ]

  return (
    <div className="flex flex-wrap items-center gap-3">
      {value.appId
        ? (
          <span className="inline-flex h-9 items-center gap-1 rounded-md border bg-muted/50 pr-1 pl-3 text-sm">
            <span className="max-w-[220px] truncate">{t('filter.app', { name: appLabel || value.appId })}</span>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="size-7"
              aria-label={t('filter.clearApp')}
              onClick={() => update('appId', '')}
            >
              <X className="size-3.5" />
            </Button>
          </span>
        )
        : null}
      <Select
        value={value.timeRange.type}
        onValueChange={(type: AppRunnerLogTimeRangeType) => {
          update('timeRange', type === 'custom'
            ? {
              type,
              range: createDefaultCustomTimeRange(),
            }
            : { type })
        }}
      >
        <SelectTrigger className="w-[150px]">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {appRunnerLogTimeRangeTypes.map(type => (
            <SelectItem key={type} value={type}>{t(timeRangeLabelKeys[type])}</SelectItem>
          ))}
        </SelectContent>
      </Select>
      {value.timeRange.type === 'custom'
        ? (
          <DateRangePicker
            className="w-[240px]"
            value={value.timeRange.range}
            onChange={(range) => {
              if (range) {
                update('timeRange', {
                  type: 'custom',
                  range: normalizeSelectedTimeRange(range),
                })
              }
            }}
            placeholder={t('dateRangePicker', { ns: 'common' })}
            disabled={{ after: new Date() }}
          />
        )
        : null}
      {environmentManagementEnabled
        ? (
          <Combobox
            options={environmentOptions}
            value={value.environmentId || allValues}
            searchValue={environments.search}
            loading={environments.loading}
            loadingMore={environments.loadingMore}
            hasMore={environments.hasMore}
            onSearchChange={environments.onSearchChange}
            onLoadMore={environments.onLoadMore}
            onChange={environmentId => update(
              'environmentId',
              environmentId === allValues ? '' : environmentId,
            )}
            closeAfterSelect
            placeholder={t('filter.allEnvironments')}
            noResultText={t('filter.noEnvironments')}
          />
        )
        : null}
      <Combobox
        options={workspaceOptions}
        value={value.workspaceId || allValues}
        searchValue={workspaces.search}
        loading={workspaces.loading}
        loadingMore={workspaces.loadingMore}
        hasMore={workspaces.hasMore}
        onSearchChange={workspaces.onSearchChange}
        onLoadMore={workspaces.onLoadMore}
        onChange={workspaceId => update(
          'workspaceId',
          workspaceId === allValues ? '' : workspaceId,
        )}
        closeAfterSelect
        placeholder={t('filter.allWorkspaces')}
        noResultText={t('filter.noWorkspaces')}
      />
      <Input
        className="w-[190px]"
        value={value.appName}
        maxLength={128}
        onChange={event => update('appName', event.target.value)}
        placeholder={t('filter.searchApps')}
      />
      <Select
        value={value.status ?? allValues}
        onValueChange={status => update(
          'status',
          status === allValues ? undefined : status as AppRunnerLogStatus,
        )}
      >
        <SelectTrigger className="w-[170px]">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={allValues}>{t('filter.allStatuses')}</SelectItem>
          {appRunnerLogStatuses.map(status => (
            <SelectItem key={status} value={status}>
              {t(statusLabelKeys[status])}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Select
        value={value.source ?? allValues}
        onValueChange={source => update(
          'source',
          source === allValues ? undefined : source as AppRunnerLogSource,
        )}
      >
        <SelectTrigger className="w-[160px]">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={allValues}>{t('filter.allSources')}</SelectItem>
          {appRunnerLogSources.map(source => (
            <SelectItem key={source} value={source}>
              {t(appRunnerLogSourceLabelKeys[source])}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Button type="button" variant="outline" onClick={onReset}>
        {t('reset', { ns: 'common' })}
        <X className="ml-2 h-4 w-4 text-destructive" />
      </Button>
    </div>
  )
}
