'use client'
import { useCallback, useEffect, useMemo, useState } from 'react'
import type { OnChangeFn, PaginationState } from '@tanstack/react-table'
import { useSearchParams } from 'next/navigation'
import { X } from 'lucide-react'
import { useDebounceFn } from 'ahooks'
import { useTranslation } from 'react-i18next'
import BreadCrumb from '@/components/breadcrumb'
import { getColumns } from '@/components/tables/audit-log-table/columns'
import { Heading } from '@/components/ui/heading'
import { Separator } from '@/components/ui/separator'
import { Input } from '@/components/ui/input'
import { Button } from '@/components/ui/button'
import { AuditLogTable } from '@/components/tables/audit-log-table/audit-log-table'
import type { AuditLogCursorDirection } from '@/services/audit-log'
import { useAuditLog } from '@/services/audit-log'
import DateRangePicker from '@/components/ui/date-range-picker'
import type { DateRange } from 'react-day-picker'
import { AuditOperationTypeEnum, AuditResourceTypeEnum } from '@/types/audit-log'
import { useDayjs } from '@/hooks/use-dayjs'
import AuditLogModal from '@/components/tables/audit-log-table/audit-log-modal'
import Combobox from '@/components/base/combobox'
import AuditLogDownloadModal from '@/components/tables/audit-log-table/audit-log-download-modal'
import { getAuditLogMaxSearchInterval } from '@/config'

export default function AuditLogPage() {
  const dayjs = useDayjs()
  const auditLogMaxSearchInterval = getAuditLogMaxSearchInterval()
  const { t } = useTranslation()
  const searchParams = useSearchParams()
  const defaultDateRange = useMemo(() => ({
    from: dayjs().subtract(auditLogMaxSearchInterval, 'days').toDate(),
    to: new Date(),
  }), [auditLogMaxSearchInterval, dayjs])
  const [workspaceId, setWorkspaceId] = useState<string>(
    searchParams.get('workspaceId') || '',
  )
  const [resourceId, setResourceId] = useState<string>('')
  const [resourceType, setResourceType] = useState<string>('')
  const [operationType, setOperationType] = useState<string>('')
  const [dateRange, setDateRange] = useState<DateRange>(defaultDateRange)

  const [{ pageIndex, pageSize }, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 50,
  })
  const [cursor, setCursor] = useState<string>()
  const [cursorDirection, setCursorDirection] = useState<AuditLogCursorDirection>('CURSOR_DIRECTION_NEXT')

  const [workspaceIdFilter, setWorkspaceIdFilter] = useState<string>('')
  const [resourceIdFilter, setResourceIdFilter] = useState<string>('')
  const [resourceTypeFilter, setResourceTypeFilter] = useState<AuditResourceTypeEnum>()
  const [operationTypeFilter, setOperationTypeFilter] = useState<AuditOperationTypeEnum>()
  const [startTimeFilter, setStartTimeFilter] = useState<string>()
  const [endTimeFilter, setEndTimeFilter] = useState<string>()

  const [isSearchRangeTooLong, setIsSearchRangeTooLong] = useState(false)

  const { data: auditLogs, isFetching } = useAuditLog({
    pageSize,
    cursor,
    cursorDirection,
    workspaceId: workspaceIdFilter,
    startTime: startTimeFilter,
    endTime: endTimeFilter,
    resourceType: resourceTypeFilter,
    resourceId: resourceIdFilter,
    operationType: operationTypeFilter,
  })

  type FilterValue = {
    workspaceId: string
    resourceType?: AuditResourceTypeEnum
    operationType?: AuditOperationTypeEnum
    resourceId: string
    dateRange?: DateRange
  }

  const { run: updateFilter } = useDebounceFn((value: FilterValue) => {
    setPagination({
      pageIndex: 0,
      pageSize: 50,
    })
    setCursor(undefined)
    setCursorDirection('CURSOR_DIRECTION_NEXT')
    const { workspaceId, resourceType, operationType, resourceId, dateRange } = value
    setWorkspaceIdFilter(workspaceId)
    setResourceIdFilter(resourceId)
    setResourceTypeFilter(resourceType)
    setOperationTypeFilter(operationType)
    if (dateRange?.from && dateRange?.to) {
      setStartTimeFilter(new Date(dateRange.from).toString())
      setEndTimeFilter(new Date(dateRange.to).toString())
    }
    else {
      setStartTimeFilter(undefined)
      setEndTimeFilter(undefined)
    }
  }, { wait: 500 })
  useEffect(() => {
    if (isSearchRangeTooLong)
      return
    updateFilter({
      workspaceId,
      resourceType,
      operationType,
      resourceId,
      dateRange,
    })
  }, [workspaceId, resourceType, operationType, resourceId, dateRange, updateFilter, isSearchRangeTooLong])

  const reset = () => {
    setPagination({
      pageIndex: 0,
      pageSize: 50,
    })
    setCursor(undefined)
    setCursorDirection('CURSOR_DIRECTION_NEXT')
    setWorkspaceId('')
    setResourceId('')
    setResourceType('')
    setOperationType('')
    setIsSearchRangeTooLong(false)
    setDateRange(defaultDateRange)
  }
  const handleDisabledDate = useCallback((date: Date) => {
    const today = new Date().valueOf()
    return date.valueOf() > today
  }, [])
  const handleDateRangeChange = useCallback((v: DateRange | undefined) => {
    setDateRange(v || defaultDateRange)
    if (v)
      setIsSearchRangeTooLong(dayjs().diff(dayjs(v.from), 'days') > auditLogMaxSearchInterval)
  }, [auditLogMaxSearchInterval, dayjs, defaultDateRange])

  const handlePaginationChange: OnChangeFn<PaginationState> = useCallback((updater: PaginationState | ((prev: PaginationState) => PaginationState)) => {
    setPagination((prev: PaginationState) => {
      const next = typeof updater === 'function' ? updater(prev) : updater
      if (next.pageSize !== prev.pageSize) {
        setCursor(undefined)
        setCursorDirection('CURSOR_DIRECTION_NEXT')
        return {
          pageIndex: 0,
          pageSize: next.pageSize,
        }
      }
      if (next.pageIndex > prev.pageIndex) {
        setCursor(auditLogs.pagination?.nextCursor)
        setCursorDirection('CURSOR_DIRECTION_NEXT')
      }
      if (next.pageIndex < prev.pageIndex) {
        setCursor(auditLogs.pagination?.prevCursor)
        setCursorDirection('CURSOR_DIRECTION_PREV')
      }
      return next
    })
  }, [auditLogs.pagination?.nextCursor, auditLogs.pagination?.prevCursor])

  const resourceTypeOptions = Object.values(AuditResourceTypeEnum).map(value => ({
    label: t(`options.resourceType.${value}`, { ns: 'auditLog' }),
    value,
  }))

  const operationTypeOptions = Object.values(AuditOperationTypeEnum).map(value => ({
    label: t(`options.operationType.${value}`, { ns: 'auditLog' }),
    value,
  }))
  const [showDetailDialog, setShowDetailDialog] = useState(false)
  const handleShowDetailDialog = useCallback(() => {
    setShowDetailDialog(true)
  }, [])
  const [showDownloadDialog, setShowDownloadDialog] = useState(false)
  const handleShowDownloadDialog = useCallback(() => {
    setShowDownloadDialog(true)
  }, [])
  const breadcrumbItems = [{
    title: 'AuditLog',
    link: '/dashboard/audit-log',
  }]
  const columns = getColumns({ showDetailDialog: handleShowDetailDialog }).map((column) => {
    if (column.header)
      column.header = t(`table.${column.header}`, { ns: 'auditLog' }) as string
    return column
  })

  return (
    <>
      <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
        <BreadCrumb items={breadcrumbItems} />

        <div className="flex items-start justify-between">
          <Heading
            title={t('title', { ns: 'auditLog' })}
            description={t('description', { ns: 'auditLog' })}
          />
          <Button variant='link' onClick={handleShowDownloadDialog}>{t('download.button', { ns: 'auditLog' })}</Button>
        </div>
        <Separator />
        <div className="flex justify-start gap-4">
          <Input placeholder={t('search.workspaceId', { ns: 'auditLog' })} value={workspaceId} onChange={e => setWorkspaceId(e.target.value)} className='w-[200px]' />
          <Combobox
            options={resourceTypeOptions} value={resourceType} onChange={v => setResourceType(v)} closeAfterSelect={true}
            placeholder={t('search.resourceType', { ns: 'auditLog' })} noResultText={t('search.noResourceType', { ns: 'auditLog' })}
          />
          <Combobox
            options={operationTypeOptions} value={operationType} onChange={v => setOperationType(v)} closeAfterSelect={true}
            placeholder={t('search.operationType', { ns: 'auditLog' })} noResultText={t('search.noOperationType', { ns: 'auditLog' })}
          />
          <Input placeholder={t('search.resourceId', { ns: 'auditLog' })} value={resourceId} onChange={e => setResourceId(e.target.value)} className='w-[200px]' />
          <DateRangePicker className='w-[220px]' placeholder={t('dateRangePicker', { ns: 'common' })} value={dateRange} onChange={handleDateRangeChange} disabled={handleDisabledDate} />
          <Button variant="outline" onClick={reset}>
            {t('reset', { ns: 'common' })}
            <X className="ml-2 h-4 w-4" color="red" />
          </Button>
        </div>

        <AuditLogTable
          pageIndex={pageIndex}
          pageSize={pageSize}
          setPagination={handlePaginationChange}
          columns={columns}
          loading={isFetching}
          data={auditLogs.events ?? []}
          isSearchRangeTooLong={isSearchRangeTooLong}
          // pageCount={auditLogs.pagination?.totalPages ?? 0}
          hasNextPage={auditLogs.pagination?.hasNextPage ?? false}
          hasPrevPage={auditLogs.pagination?.hasPrevPage ?? false}
          onShowDownloadDialogClick={handleShowDownloadDialog}
        />
        <AuditLogModal open={showDetailDialog} onOpenChange={setShowDetailDialog} />
        <AuditLogDownloadModal dateRange={dateRange!} open={showDownloadDialog} onOpenChange={setShowDownloadDialog} />
      </div >
    </>
  )
}
