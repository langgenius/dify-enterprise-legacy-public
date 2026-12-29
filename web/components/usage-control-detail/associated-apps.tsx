'use client'

import { useEffect, useMemo, useState } from 'react'
import type { PaginationState } from '@tanstack/react-table'
import { useDebounceFn } from 'ahooks'
import { useTranslation } from 'react-i18next'
import Input from '@/components/base/input'
import { Button } from '@/components/ui/button'
import { StandardTable } from '@/components/base/standard-table'
import { getAppsColumns } from '@/components/tables/usage-control-table/apps-columns'
import { useAppsInGroup, useRemoveGroupApp } from '@/services/usage-control'
import { toast } from 'sonner'
import type { AppInGroup, AppsSortState, SortField } from '@/types/usage-control'
import { AddAppToGroupDialog } from '../usage-control-dialogs/add-app-to-group-dialog'
import { RemoveAppDialog } from '../usage-control-dialogs/remove-app-dialog'

type AssociatedAppsProps = {
  resourceGroupId: string
  resourceGroupName?: string
}

export function AssociatedApps({ resourceGroupId }: AssociatedAppsProps) {
  const { t } = useTranslation()
  const [searchTerm, setSearchTerm] = useState('')
  const [searchTermFilter, setSearchTermFilter] = useState('')
  const [dialogOpen, setDialogOpen] = useState(false)
  const [removeDialogOpen, setRemoveDialogOpen] = useState(false)
  const [appToRemove, setAppToRemove] = useState<AppInGroup | null>(null)
  const [{ pageIndex, pageSize }, setPagination]
    = useState<PaginationState>({
      pageIndex: 0,
      pageSize: 10,
    })

  const { run: updateSearchFilter } = useDebounceFn((value) => {
    setSearchTermFilter(value)
  }, { wait: 500 })

  useEffect(() => {
    updateSearchFilter(searchTerm)
  }, [searchTerm, updateSearchFilter])

  const {
    data: appsData,
    isFetching,
  } = useAppsInGroup({
    resourceGroupId,
    pageNumber: pageIndex + 1,
    resultsPerPage: pageSize,
    search: searchTermFilter || undefined,
  })

  const removeGroupApp = useRemoveGroupApp()

  const [sortState, setSortState] = useState<AppsSortState>({
    field: 'tokenUsage',
    order: null,
  })

  const resourceGroupName = appsData.data?.[0]?.name
  const handleSort = (field: SortField) => {
    setSortState((prev) => {
      if (prev.field === field) {
        if (prev.order === null) {
          return {
            field,
            order: 'asc',
          }
        }
        if (prev.order === 'asc') {
          return {
            field,
            order: 'desc',
          }
        }
        return {
          field,
          order: null,
        }
      }
      else {
        return {
          field,
          order: 'asc',
        }
      }
    })
    setPagination({
      pageIndex: 0,
      pageSize,
    })
  }

  const sortedData = useMemo(() => {
    const data = appsData.data ?? []
    if (!sortState.order) return data

    return [...data].sort((a, b) => {
      const aValue = a[sortState.field] as number
      const bValue = b[sortState.field] as number
      return sortState.order === 'asc' ? bValue - aValue : aValue - bValue
    })
  }, [appsData.data, sortState])

  const handleRemoveApp = (app: AppInGroup) => {
    setAppToRemove(app)
    setRemoveDialogOpen(true)
  }

  const handleConfirmRemove = async () => {
    if (!appToRemove) return
    try {
      await removeGroupApp.mutateAsync({
        resourceGroupId,
        appId: appToRemove.id,
      })
      toast.success(t('removeSuccess', { ns: 'common' }))
      setRemoveDialogOpen(false)
      setAppToRemove(null)
    }
    catch (error) {
      console.error('移除应用失败:', error)
    }
  }

  const columns = getAppsColumns(t, sortState, handleSort, handleRemoveApp)

  return (
    <div className="resource-groups-page space-y-4">
      <div className="flex items-center justify-between gap-4">
        <Input
          showLeftIcon
          wrapperClassName="associated-apps-search"
          placeholder={t('searchApps', { ns: 'usageControl' })}
          value={searchTerm}
          onChange={e => setSearchTerm(e.target.value)}
          className="w-64"
        />
        <Button className="h-8 px-2 text-xs" onClick={() =>
          setDialogOpen(true)}>
          {t('addAppToGroup', { ns: 'usageControl' })}
        </Button>
      </div>
      <StandardTable
        pageIndex={pageIndex}
        pageSize={pageSize}
        setPaginationAction={setPagination}
        columns={columns}
        loading={isFetching}
        totalCount={appsData.pagination?.totalCount ?? 0}
        summaryDescription={t('appsFound', {
          ns: 'usageControl',
          count: appsData.pagination?.totalCount ?? 0,
        })}
        data={sortedData ?? []}
        pageCount={appsData.pagination?.totalPages ?? 0}
        className="h-[calc(100vh-400px)]"
      />

      <AddAppToGroupDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        resourceGroupName={resourceGroupName}
        resourceGroupId={resourceGroupId}
      />

      <RemoveAppDialog
        open={removeDialogOpen}
        onOpenChange={setRemoveDialogOpen}
        appName={appToRemove?.name || ''}
        onConfirm={handleConfirmRemove}
      />
    </div>
  )
}
