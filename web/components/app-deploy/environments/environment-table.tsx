'use client'

import { useEffect, useMemo, useState } from 'react'
import type { PaginationState } from '@tanstack/react-table'
import { useDebounceFn } from 'ahooks'
import { LayoutGrid, List, RotateCcw } from 'lucide-react'
import { useRouter } from 'next/navigation'
import { useTranslation } from 'react-i18next'
import { PaginationBar, StandardTable } from '@/components/base/standard-table'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import {
  environmentModeFilter,
  environmentStatusFilter,
  useEnvironmentActivity,
  useEnvironments,
} from '@/services/environments'
import { getEnvironmentColumns } from './columns'
import { EnvironmentCards } from './environment-cards'
import { activityByEnvironment } from './environment-metrics'

const ALL = 'all'
const ENVIRONMENT_MODES = [
  'ENVIRONMENT_MODE_SHARED',
  'ENVIRONMENT_MODE_ISOLATED',
] as const
const ENVIRONMENT_STATUSES = [
  'ENVIRONMENT_STATUS_PENDING',
  'ENVIRONMENT_STATUS_READY',
  'ENVIRONMENT_STATUS_FAILED',
] as const

export function EnvironmentTable() {
  const { t } = useTranslation('environment')
  const router = useRouter()
  const [view, setView] = useState<'cards' | 'table'>('cards')
  const [{ pageIndex, pageSize }, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 10,
  })
  const [name, setName] = useState('')
  const [displayNameFilter, setDisplayNameFilter] = useState('')
  const [mode, setMode] = useState(ALL)
  const [status, setStatus] = useState(ALL)
  const tableView = view === 'table'

  const { run: updateTextFilter } = useDebounceFn((displayName: string) => {
    setPagination(current => ({
      ...current,
      pageIndex: 0,
    }))
    setDisplayNameFilter(displayName.trim())
  }, { wait: 400 })

  useEffect(() => {
    updateTextFilter(name)
  }, [name, updateTextFilter])

  // Filters belong to the table view, so the cards ask for the whole list
  // rather than for whatever the hidden filters were last set to.
  const environmentsQuery = useEnvironments({
    displayName: tableView ? displayNameFilter || undefined : undefined,
    namespace: undefined,
    mode: tableView ? environmentModeFilter(mode) : undefined,
    status: tableView ? environmentStatusFilter(status) : undefined,
    pageNumber: pageIndex + 1,
    resultsPerPage: pageSize,
  })

  const response = environmentsQuery.data
  const environments = useMemo(() => response?.data ?? [], [response])
  const environmentIds = useMemo(
    () => environments.flatMap(environment => environment.id ? [environment.id] : []),
    [environments],
  )
  const activityQuery = useEnvironmentActivity(environmentIds)
  const activity = useMemo(() => activityByEnvironment(activityQuery.data?.data), [activityQuery.data])
  const columns = useMemo(() => getEnvironmentColumns(t, activity), [t, activity])

  const reset = () => {
    setName('')
    setDisplayNameFilter('')
    setMode(ALL)
    setStatus(ALL)
    setPagination(current => ({
      ...current,
      pageIndex: 0,
    }))
  }

  const changeMode = (value: string) => {
    setMode(value)
    setPagination(current => ({
      ...current,
      pageIndex: 0,
    }))
  }

  const changeStatus = (value: string) => {
    setStatus(value)
    setPagination(current => ({
      ...current,
      pageIndex: 0,
    }))
  }

  const pagination = response?.pagination
  const totalCount = pagination?.totalCount ?? 0

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-3">
          {tableView
            ? (
              <>
                <Input
                  value={name}
                  placeholder={t('filters.name')}
                  className="w-[240px]"
                  onChange={event => setName(event.target.value)}
                />
                <Select value={mode} onValueChange={changeMode}>
                  <SelectTrigger className="w-[140px]">
                    <SelectValue placeholder={t('filters.mode')} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={ALL}>{t('filters.allModes')}</SelectItem>
                    {ENVIRONMENT_MODES.map(value => (
                      <SelectItem key={value} value={value}>{t(`mode.${value}`)}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Select value={status} onValueChange={changeStatus}>
                  <SelectTrigger className="w-[140px]">
                    <SelectValue placeholder={t('filters.status')} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={ALL}>{t('filters.allStatuses')}</SelectItem>
                    {ENVIRONMENT_STATUSES.map(value => (
                      <SelectItem key={value} value={value}>{t(`status.${value}`)}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Button variant="ghost" size="sm" onClick={reset}>
                  <RotateCcw className="mr-2 size-4" />
                  {t('reset', { ns: 'common' })}
                </Button>
              </>
            )
            : null}
        </div>
        <ToggleGroup
          type="single"
          variant="outline"
          value={view}
          onValueChange={(value) => {
            if (value === 'cards' || value === 'table') {
              setView(value)
              setPagination(current => ({
                ...current,
                pageIndex: 0,
              }))
            }
          }}
        >
          <ToggleGroupItem value="cards">
            <LayoutGrid className="size-4" />
            {t('list.cardView')}
          </ToggleGroupItem>
          <ToggleGroupItem value="table">
            <List className="size-4" />
            {t('list.tableView')}
          </ToggleGroupItem>
        </ToggleGroup>
      </div>

      {environmentsQuery.isError
        ? (
          <Alert variant="destructive">
            <AlertTitle>{t('list.errorTitle')}</AlertTitle>
            <AlertDescription>{t('list.errorDescription')}</AlertDescription>
          </Alert>
        )
        : null}

      {tableView
        ? (
          <StandardTable
            columns={columns}
            data={environments}
            loading={environmentsQuery.isFetching}
            pageIndex={pageIndex}
            pageSize={pageSize}
            setPaginationAction={setPagination}
            totalCount={totalCount}
            pageCount={pagination?.totalPages ?? 0}
            summaryDescription={t('list.summary', { count: totalCount })}
            onRowClick={(environment) => {
              if (environment.id)
                router.push(`/dashboard/environments/${environment.id}`)
            }}
          />
        )
        : (
          <div className="space-y-2">
            <EnvironmentCards
              environments={environments}
              activity={activity}
              emptyDescription={t('list.empty')}
            />
            <PaginationBar
              summaryDescription={t('list.summary', { count: totalCount })}
              pageSize={pageSize}
              pageNumber={pageIndex + 1}
              pageCount={pagination?.totalPages ?? 0}
              hasPreviousPage={pageIndex > 0}
              hasNextPage={pageIndex + 1 < (pagination?.totalPages ?? 0)}
              onPageChange={(target) => {
                const lastPageIndex = Math.max(0, (pagination?.totalPages ?? 1) - 1)
                setPagination(current => ({
                  ...current,
                  pageIndex: target === 'first'
                    ? 0
                    : target === 'previous'
                      ? Math.max(0, current.pageIndex - 1)
                      : target === 'next'
                        ? Math.min(lastPageIndex, current.pageIndex + 1)
                        : lastPageIndex,
                }))
              }}
            />
          </div>
        )}
    </div>
  )
}
