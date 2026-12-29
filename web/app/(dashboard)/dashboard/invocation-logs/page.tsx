'use client'

import { useDebounce, useDebounceFn } from 'ahooks'
import Link from 'next/link'
import { useRouter, useSearchParams } from 'next/navigation'
import { useCallback, useMemo, useState } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import BreadCrumb from '@/components/breadcrumb'
import { AppRunnerLogFilters } from '@/components/app-deploy/app-runner-logs/filters'
import type { AppRunnerLogFilterValue } from '@/components/app-deploy/app-runner-logs/filter-value'
import {
  appRunnerLogFilterValueFrom,
  builtInEnvironmentValue,
  initialAppRunnerLogFilterValue,
  isApplicableTimeRange,
  toAppRunnerLogFilter,
} from '@/components/app-deploy/app-runner-logs/filter-value'
import { getAppRunnerLogColumns } from '@/components/app-deploy/app-runner-logs/columns'
import {
  AppRunnerLogDetail,
  hasAppRunnerLogDetail,
} from '@/components/app-deploy/app-runner-logs/log-detail'
import {
  appRunnerLogPage,
  firstAppRunnerLogPage,
} from '@/components/app-deploy/app-runner-logs/paging'
import { AppRunnerLogSummaryBar } from '@/components/app-deploy/app-runner-logs/summary-bar'
import { CursorTable } from '@/components/base/standard-table'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Heading } from '@/components/ui/heading'
import {
  useAppRunnerLogSummary,
  useAppRunnerLogs,
} from '@/services/app-runner-logs'
import { useApp } from '@/services/apps'
import {
  isEnvironmentManagementEnabled,
  useEnvironmentCapabilities,
  useEnvironmentOptions,
} from '@/services/environments'
import { useWorkspaceOptions } from '@/services/workspaces'
import type { AppRunnerLog } from '@/server/api/appdeploy/v1'

const defaultPageSize = 50
const pageSizeOptions = [20, 50, 100]

function filterOptions<T extends {
  id?: string,
  displayName?: string
}>(items: T[]) {
  return items.flatMap((item) => {
    if (!item.id)
      return []
    return [{
      value: item.id,
      label: item.displayName || item.id,
    }]
  })
}

export default function AppRunnerLogsPage() {
  const { t } = useTranslation('appRunnerLogs')
  const router = useRouter()
  const searchParams = useSearchParams()
  const [drilledFilterValue] = useState(() => appRunnerLogFilterValueFrom(searchParams))
  const [filters, setFilters] = useState<AppRunnerLogFilterValue>(drilledFilterValue)
  const [appliedFilterValue, setAppliedFilterValue] = useState(drilledFilterValue)
  const [page, setPage] = useState(firstAppRunnerLogPage)
  const [pageSize, setPageSize] = useState(defaultPageSize)
  const [expandedId, setExpandedId] = useState<string>()
  const [workspaceSearch, setWorkspaceSearch] = useState('')
  const [environmentSearch, setEnvironmentSearch] = useState('')
  const debouncedWorkspaceSearch = useDebounce(workspaceSearch, { wait: 300 })
  const debouncedEnvironmentSearch = useDebounce(environmentSearch, { wait: 300 })
  const capabilitiesQuery = useEnvironmentCapabilities(true)
  const environmentManagementEnabled = isEnvironmentManagementEnabled(capabilitiesQuery.data?.backend)
  const appliedFilter = useMemo(
    () => toAppRunnerLogFilter(appliedFilterValue, environmentManagementEnabled),
    [appliedFilterValue, environmentManagementEnabled],
  )

  const { run: applyFilters, cancel: cancelApplyingFilters } = useDebounceFn((value: AppRunnerLogFilterValue) => {
    setAppliedFilterValue(value)
    setPage(firstAppRunnerLogPage)
    setExpandedId(undefined)
  }, { wait: 400 })

  const changeFilters = useCallback((value: AppRunnerLogFilterValue) => {
    setFilters(value)
    if (isApplicableTimeRange(value.timeRange))
      applyFilters(value)
  }, [applyFilters])

  const drilledAppQuery = useApp(filters.appId, Boolean(filters.appId))
  const workspacesQuery = useWorkspaceOptions(debouncedWorkspaceSearch)
  const environmentsQuery = useEnvironmentOptions(
    debouncedEnvironmentSearch,
    capabilitiesQuery.isSuccess && environmentManagementEnabled,
  )
  const interactionsQuery = useAppRunnerLogs({
    filter: appliedFilter,
    pageToken: page.pageToken,
    direction: page.direction,
    pageSize,
  }, capabilitiesQuery.isSuccess)
  const summaryQuery = useAppRunnerLogSummary(appliedFilter, capabilitiesQuery.isSuccess)

  const interactions = interactionsQuery.data
  const totalCount = summaryQuery.data?.totalCount ?? 0
  const pageCount = Math.ceil(totalCount / pageSize)
  const recordsUnavailable = capabilitiesQuery.isError || interactionsQuery.isError || summaryQuery.isError
  const recordsLoading = capabilitiesQuery.isPending || interactionsQuery.isFetching || summaryQuery.isFetching

  const workspaceOptions = useMemo(() => (workspacesQuery.data?.pages ?? []).flatMap(result => result.data ?? []).flatMap((workspace) => {
    if (!workspace.id)
      return []
    return [{
      value: workspace.id,
      label: workspace.name || workspace.id,
    }]
  }), [workspacesQuery.data?.pages])
  const environmentOptions = useMemo(() => {
    const options = filterOptions((environmentsQuery.data?.pages ?? []).flatMap(result => result.data ?? []))
    const selected = filters.environmentId
    if (!selected || selected === builtInEnvironmentValue || options.some(option => option.value === selected))
      return options
    const drilled = drilledAppQuery.data?.deployments?.find(deployment => deployment.environment?.id === selected)
    return [...options, {
      value: selected,
      label: drilled?.environment?.displayName || selected,
    }]
  }, [drilledAppQuery.data?.deployments, environmentsQuery.data?.pages, filters.environmentId])
  const columns = useMemo(
    () => getAppRunnerLogColumns(t, environmentManagementEnabled),
    [environmentManagementEnabled, t],
  )

  const toggleRow = useCallback((interaction: AppRunnerLog) => {
    setExpandedId(current => current === interaction.id ? undefined : interaction.id)
  }, [])

  const resetFilters = useCallback(() => {
    cancelApplyingFilters()
    setWorkspaceSearch('')
    setEnvironmentSearch('')
    setFilters(initialAppRunnerLogFilterValue)
    setAppliedFilterValue(initialAppRunnerLogFilterValue)
    setPage(firstAppRunnerLogPage)
    setExpandedId(undefined)
    if (searchParams.size > 0)
      router.replace('/dashboard/invocation-logs', { scroll: false })
  }, [cancelApplyingFilters, router, searchParams])

  return (
    <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
      <BreadCrumb items={[
        {
          title: 'AppRunnerLogs',
          link: '/dashboard/invocation-logs',
        },
      ]} />
      <Heading
        title={t('title')}
        description={t(environmentManagementEnabled ? 'description' : 'builtInDescription')}
      />
      <AppRunnerLogFilters
        value={filters}
        appLabel={drilledAppQuery.data?.app?.name}
        workspaces={{
          items: workspaceOptions,
          search: workspaceSearch,
          loading: workspacesQuery.isLoading,
          loadingMore: workspacesQuery.isFetchingNextPage,
          hasMore: Boolean(workspacesQuery.hasNextPage),
          onSearchChange: setWorkspaceSearch,
          onLoadMore: () => workspacesQuery.fetchNextPage(),
        }}
        environments={{
          items: environmentOptions,
          search: environmentSearch,
          loading: environmentsQuery.isLoading,
          loadingMore: environmentsQuery.isFetchingNextPage,
          hasMore: Boolean(environmentsQuery.hasNextPage),
          onSearchChange: setEnvironmentSearch,
          onLoadMore: () => environmentsQuery.fetchNextPage(),
        }}
        environmentManagementEnabled={environmentManagementEnabled}
        onChange={changeFilters}
        onReset={resetFilters}
      />
      {recordsUnavailable
        ? (
          <Alert variant="destructive">
            <AlertTitle>{t('list.errorTitle')}</AlertTitle>
            <AlertDescription className="flex items-center justify-between gap-4">
              <span>{t('list.errorDescription')}</span>
              <Button
                variant="outline"
                size="sm"
                onClick={() => {
                  if (capabilitiesQuery.isError) {
                    capabilitiesQuery.refetch()
                    return
                  }
                  interactionsQuery.refetch()
                  summaryQuery.refetch()
                }}
              >
                {t('list.retry')}
              </Button>
            </AlertDescription>
          </Alert>
        )
        : (
          <>
            <AppRunnerLogSummaryBar
              totalCount={totalCount}
              failedCount={summaryQuery.data?.failedCount ?? 0}
              loading={recordsLoading}
            />
            <CursorTable
              columns={columns}
              data={interactions?.data ?? []}
              loading={recordsLoading}
              summaryDescription={(
                <Trans
                  i18nKey="footer.otelHint"
                  ns="appRunnerLogs"
                  components={{
                    dataPush: <Link href="/dashboard/otel" className="text-primary hover:underline" />,
                  }}
                />
              )}
              pageNumber={page.pageNumber}
              pageCount={pageCount}
              pageSize={pageSize}
              pageSizeOptions={pageSizeOptions}
              hasPreviousPage={Boolean(interactions?.previousPageToken)}
              hasNextPage={Boolean(interactions?.nextPageToken)}
              onPageChange={(target) => {
                setExpandedId(undefined)
                setPage(current => appRunnerLogPage(target, current, interactions, pageCount))
              }}
              onPageSizeChange={(size) => {
                setPageSize(size)
                setPage(firstAppRunnerLogPage)
                setExpandedId(undefined)
              }}
              onRowClick={toggleRow}
              isRowClickable={hasAppRunnerLogDetail}
              expandedId={expandedId}
              renderExpandedRow={interaction => interaction.id === expandedId
                ? <AppRunnerLogDetail interaction={interaction} />
                : null}
            />
          </>
        )}
    </div>
  )
}
