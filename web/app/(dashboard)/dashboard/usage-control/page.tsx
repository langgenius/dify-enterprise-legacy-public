'use client'

import { useEffect, useState } from 'react'
import type { PaginationState } from '@tanstack/react-table'
import { useDebounceFn } from 'ahooks'
import { useTranslation } from 'react-i18next'
import BreadCrumb from '@/components/breadcrumb'
import Input from '@/components/base/input'
import { Heading } from '@/components/ui/heading'
import { useResourceGroups } from '@/services/usage-control'
import { StandardTable } from '@/components/base/standard-table'
import { getColumns } from '@/components/tables/usage-control-table/columns'
import { CreateResourceGroupDialog } from '@/components/usage-control-dialogs/create-resource-group-dialog'

export default function ResourceGroupsPage() {
  const { t } = useTranslation()
  const [{ pageIndex, pageSize }, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 10,
  })

  const [searchTerm, setSearchTerm] = useState('')
  const [searchTermFilter, setSearchTermFilter] = useState('')

  const { run: updateSearchFilter } = useDebounceFn((value) => {
    setSearchTermFilter(value)
  }, { wait: 500 })

  useEffect(() => {
    updateSearchFilter(searchTerm)
  }, [searchTerm, updateSearchFilter])

  const { data: resourceGroups, isFetching } = useResourceGroups({
    pageNumber: pageIndex + 1,
    resultsPerPage: pageSize,
    search: searchTermFilter || undefined,
  })

  const breadcrumbItems = [
    {
      title: t('UsageControl', { ns: 'dashboard' }),
      link: '/dashboard/usage-control',
    },
  ]

  const columns = getColumns(t)

  return (
    <>
      <div className="resource-groups-page flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
        <BreadCrumb items={breadcrumbItems} />
        <div className="flex items-start justify-between">
          <Heading
            title={t('title', { ns: 'usageControl' })}
            description={t('description', { ns: 'usageControl' })}
          />
          <div className="mt-6 mr-4">
            <CreateResourceGroupDialog />
          </div>
        </div>
        <Input
          showLeftIcon
          wrapperClassName="associated-apps-search"
          placeholder="搜索资源组名称"
          value={searchTerm}
          onChange={e => setSearchTerm(e.target.value)}
          className="w-64"
        />
        <StandardTable
          pageIndex={pageIndex}
          pageSize={pageSize}
          setPaginationAction={setPagination}
          columns={columns}
          loading={isFetching}
          totalCount={resourceGroups.pagination?.totalCount ?? 0}
          summaryDescription={t('resourceGroupsFound', {
            ns: 'usageControl',
            count: resourceGroups.pagination?.totalCount ?? 0,
          })}
          data={resourceGroups.data ?? []}
          pageCount={resourceGroups.pagination?.totalPages ?? 0}
        />
      </div>
    </>
  )
}
