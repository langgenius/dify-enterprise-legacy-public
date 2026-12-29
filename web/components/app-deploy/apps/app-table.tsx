'use client'

import { useMemo, useState } from 'react'
import type { PaginationState } from '@tanstack/react-table'
import { useDebounce } from 'ahooks'
import { LayoutGrid, Search, SearchX } from 'lucide-react'
import { useRouter } from 'next/navigation'
import { useTranslation } from 'react-i18next'
import { StandardTable } from '@/components/base/standard-table'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import type { DashboardAppSortBy } from '@/services/apps'
import { useApps } from '@/services/apps'
import { isEnvironmentManagementEnabled, useEnvironmentCapabilities } from '@/services/environments'
import type { AppSort } from './columns'
import { getAppColumns } from './columns'
import type { AppFilterValue } from './filters'
import { AppFilters, appStatusFilters, emptyAppFilters, hasAppFilters } from './filters'

const defaultSort: AppSort = {
  sortBy: 'DASHBOARD_APP_SORT_BY_INVOCATIONS',
  sortOrder: 'DASHBOARD_APP_SORT_ORDER_DESCENDING',
}

function nextSort(sort: AppSort, sortBy: DashboardAppSortBy): AppSort {
  if (sortBy === defaultSort.sortBy) {
    return {
      sortBy,
      sortOrder: sort.sortBy === sortBy && sort.sortOrder === 'DASHBOARD_APP_SORT_ORDER_DESCENDING'
        ? 'DASHBOARD_APP_SORT_ORDER_ASCENDING'
        : 'DASHBOARD_APP_SORT_ORDER_DESCENDING',
    }
  }
  if (sort.sortBy !== sortBy) {
    return {
      sortBy,
      sortOrder: 'DASHBOARD_APP_SORT_ORDER_ASCENDING',
    }
  }
  if (sort.sortOrder === 'DASHBOARD_APP_SORT_ORDER_ASCENDING') {
    return {
      sortBy,
      sortOrder: 'DASHBOARD_APP_SORT_ORDER_DESCENDING',
    }
  }
  return defaultSort
}

export function AppTable() {
  const { t } = useTranslation('apps')
  const router = useRouter()
  const [{ pageIndex, pageSize }, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 20,
  })
  const [search, setSearch] = useState('')
  const appliedSearch = useDebounce(search.trim(), { wait: 400 })
  const [filters, setFilters] = useState<AppFilterValue>(emptyAppFilters)
  const [sort, setSort] = useState<AppSort>(defaultSort)

  const toFirstPage = () => setPagination(current => ({
    ...current,
    pageIndex: 0,
  }))

  const appsQuery = useApps({
    search: appliedSearch || undefined,
    workspaceIds: filters.workspaceIds,
    appTypes: filters.appTypes,
    statuses: appStatusFilters(filters),
    sortBy: sort.sortBy,
    sortOrder: sort.sortOrder,
    pageNumber: pageIndex + 1,
    resultsPerPage: pageSize,
  })
  const capabilitiesQuery = useEnvironmentCapabilities(true)
  const environmentsEnabled = isEnvironmentManagementEnabled(capabilitiesQuery.data?.backend)
  const invocationsUnavailable = Boolean(appsQuery.data?.invocationsUnavailable)
  const columns = useMemo(() => getAppColumns(t, sort, (sortBy) => {
    setSort(nextSort(sort, sortBy))
    toFirstPage()
  }, environmentsEnabled, invocationsUnavailable), [t, sort, environmentsEnabled, invocationsUnavailable])

  const apps = appsQuery.data?.data ?? []
  const pagination = appsQuery.data?.pagination
  const totalCount = pagination?.totalCount ?? 0
  const narrowed = Boolean(appliedSearch || search) || hasAppFilters(filters)
  const clear = () => {
    setSearch('')
    setFilters(emptyAppFilters)
    toFirstPage()
  }

  // Kept data still answers the previous filters, so an empty state read off it would lie.
  const answered = appsQuery.isSuccess && !appsQuery.isPlaceholderData

  if (answered && totalCount === 0 && !narrowed)
    return <NoApps />

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative w-[280px]">
          <Search aria-hidden className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={search}
            placeholder={t('filters.search')}
            className="pl-9"
            onChange={(event) => {
              setSearch(event.target.value)
              toFirstPage()
            }}
          />
        </div>
        <AppFilters
          value={filters}
          onChange={(value) => {
            setFilters(value)
            toFirstPage()
          }}
        />
      </div>

      {appsQuery.isError
        ? (
          <Alert variant="destructive">
            <AlertTitle>{t('list.errorTitle')}</AlertTitle>
            <AlertDescription className="flex items-center justify-between gap-4">
              <span>{t('list.errorDescription')}</span>
              <Button variant="outline" size="sm" onClick={() => appsQuery.refetch()}>
                {t('list.retry')}
              </Button>
            </AlertDescription>
          </Alert>
        )
        : null}

      {invocationsUnavailable && sort.sortBy === defaultSort.sortBy
        ? <p className="text-sm text-muted-foreground">{t('invocations.sortFallback')}</p>
        : null}

      {answered && totalCount === 0
        ? <NoMatch onClear={clear} />
        : (
          <StandardTable
            fixedLayout
            columns={columns}
            data={apps}
            loading={appsQuery.isFetching}
            refreshing={appsQuery.isPlaceholderData}
            pageIndex={pageIndex}
            pageSize={pageSize}
            setPaginationAction={setPagination}
            totalCount={totalCount}
            pageCount={pagination?.totalPages ?? 0}
            summaryDescription={t('list.summary', { count: totalCount })}
            emptyDescription={t('list.noMatchTitle')}
            isRowClickable={app => Boolean(app.appId)}
            onRowClick={app => router.push(`/dashboard/apps/${app.appId}`)}
          />
        )}
    </div>
  )
}

function NoApps() {
  const { t } = useTranslation('apps')
  return (
    <div className="flex h-64 flex-col items-center justify-center gap-2 rounded-md border border-dashed text-center">
      <LayoutGrid aria-hidden className="size-8 text-muted-foreground" />
      <p className="font-medium">{t('list.emptyTitle')}</p>
      <p className="text-sm text-muted-foreground">{t('list.emptyDescription')}</p>
    </div>
  )
}

function NoMatch({ onClear }: { onClear: () => void }) {
  const { t } = useTranslation('apps')
  return (
    <div className="flex h-64 flex-col items-center justify-center gap-2 rounded-md border border-dashed text-center">
      <SearchX aria-hidden className="size-8 text-muted-foreground" />
      <p className="font-medium">{t('list.noMatchTitle')}</p>
      <p className="text-sm text-muted-foreground">{t('list.noMatch')}</p>
      <Button variant="outline" size="sm" className="mt-2" onClick={onClear}>
        {t('list.clearFilters')}
      </Button>
    </div>
  )
}
