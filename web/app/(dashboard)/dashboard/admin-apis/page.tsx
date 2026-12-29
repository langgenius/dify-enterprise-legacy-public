'use client'
import { useState } from 'react'
import type { PaginationState } from '@tanstack/react-table'
import { useTranslation } from 'react-i18next'
import { DownloadCloudIcon } from 'lucide-react'
import BreadCrumb from '@/components/breadcrumb'
import { Heading } from '@/components/ui/heading'
import { Separator } from '@/components/ui/separator'
import { useAdminApis } from '@/services/admin-apis'
import AddApiKeyDialog from '@/components/tables/admin-apis-table/add-api-key-dialog'
import { getColumns } from '@/components/tables/admin-apis-table/columns'
import CopyToClipboard from '@/components/copy-to-clipboard'
import { StandardTable } from '@/components/base/standard-table'

export default function AdminApisPage() {
  const { t } = useTranslation()
  const [{ pageIndex, pageSize }, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 10,
  })
  const { data: adminApis, isFetching } = useAdminApis({
    status: '',
    reverse: true,
    pageNumber: pageIndex + 1,
    resultsPerPage: pageSize,
  })
  const breadcrumbItems = [
    {
      title: 'AdminApis',
      link: '/dashboard/admin-apis',
    },
  ]
  const columns = getColumns().map((column) => {
    if (column.header)
      column.header = t(`table.${column.header}`, { ns: 'adminApis' }) as string
    return column
  })
  const openapiUrl = `${window.location.origin}/admin-api/v1`

  const handleDownload = function () {
    const a = document.createElement('a')
    a.href = '/Dify Enterprise Admin APIs.postman_collection.json'
    a.download = 'Dify Enterprise Admin APIs.postman_collection.json'
    a.click()
  }

  return (
    <>
      <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
        <BreadCrumb items={breadcrumbItems} />
        <div className="flex items-start justify-between">
          <Heading
            title={t('title', { ns: 'adminApis' })}
            description={t('description', { ns: 'adminApis' })}
          />
          <AddApiKeyDialog />
        </div>
        <div className='flex items-center gap-x-4'>
          <div className='flex items-center gap-x-2'>
            <div>{t('apiServer', { ns: 'adminApis' })}:</div>
            <div className='flex items-center text-gray-600'>
              <span className='mr-1'>{openapiUrl}</span>
              <CopyToClipboard value={openapiUrl} />
            </div>
          </div>
          <div className='h-3 w-px bg-gray-300'></div>
          <div className='flex cursor-pointer items-center gap-x-2 text-blue-600' onClick={handleDownload}>
            <span>{t('docs', { ns: 'adminApis' })}</span>
            <DownloadCloudIcon className='size-4' />
          </div>
        </div>
        <Separator />
        <StandardTable
          pageIndex={pageIndex}
          pageSize={pageSize}
          setPaginationAction={setPagination}
          columns={columns}
          loading={isFetching}
          totalCount={adminApis.pagination?.totalCount ?? 0}
          summaryDescription={t('adminApisFound', {
            ns: 'adminApis',
            count: adminApis.pagination?.totalCount ?? 0,
          })}
          data={adminApis.data ?? []}
          pageCount={adminApis.pagination?.totalPages ?? 0}
        />
      </div>
    </>
  )
}
