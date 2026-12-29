'use client'
import { useEffect, useState } from 'react'
import type { PaginationState } from '@tanstack/react-table'
import { X } from 'lucide-react'
import { useSearchParams } from 'next/navigation'
import { useDebounceFn } from 'ahooks'
import { useTranslation } from 'react-i18next'
import BreadCrumb from '@/components/breadcrumb'
import { Heading } from '@/components/ui/heading'
import { Separator } from '@/components/ui/separator'
import { useWorkspaces } from '@/services/workspaces'
import AddWorkspaceDialog from '@/components/tables/workspace-tables/cell/add-workspace-dialog'
import { getColumns } from '@/components/tables/workspace-tables/columns'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Button } from '@/components/ui/button'
import { StandardTable } from '@/components/base/standard-table'

export default function WorkspacesPage() {
  const { t } = useTranslation()
  const searchParams = useSearchParams()

  const [workspaceId, setWorkspaceId] = useState<string>(
    searchParams.get('workspaceId') || '',
  )
  const [name, setName] = useState<string>('')
  const [status, setStatus] = useState<string>('normal')

  const [{ pageIndex, pageSize }, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 10,
  })

  const [workspaceIdFilter, setWorkspaceIdFilter] = useState<string>('')
  const [nameFilter, setNameFilter] = useState<string>('')
  const [statusFilter, setStatusFilter] = useState<string>('normal')

  const { data: workspaces, isFetching } = useWorkspaces({
    reverse: true,
    pageNumber: pageIndex + 1,
    resultsPerPage: pageSize,
    name: nameFilter,
    status: statusFilter,
    workspaceId: workspaceIdFilter,
  })

  const { run: updateFilter } = useDebounceFn((value) => {
    const { name, status, workspaceId } = value
    setWorkspaceIdFilter(workspaceId)
    setNameFilter(name)
    setStatusFilter(status)
  }, { wait: 500 })
  useEffect(() => {
    updateFilter({
      name,
      status,
      workspaceId,
    })
  }, [name, status, workspaceId, updateFilter])

  const reset = () => {
    setPagination({
      pageIndex: 0,
      pageSize: 10,
    })
    setWorkspaceId('')
    setName('')
    setStatus('normal')
  }

  const breadcrumbItems = [
    {
      title: 'Workspaces',
      link: '/dashboard/workspaces',
    },
  ]
  const columns = getColumns().map((column) => {
    if (column.header)
      column.header = t(`table.${column.header}`, { ns: 'workspace' }) as string

    return column
  })

  return (
    <>
      <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
        <BreadCrumb items={breadcrumbItems} />

        <div className="flex items-start justify-between">
          <Heading
            title={t('title', { ns: 'workspace' })}
            description={t('description', { ns: 'workspace' })}
          />

          <AddWorkspaceDialog />
        </div>
        <Separator />

        <div className="flex justify-start gap-4">
          <Input
            placeholder={t('search.id', { ns: 'workspace' }) as string}
            value={workspaceId}
            onChange={event => setWorkspaceId(event.target.value)}
            className="w-[200px]"
          />
          <Input
            placeholder={t('search.name', { ns: 'workspace' }) as string}
            value={name}
            onChange={event => setName(event.target.value)}
            className="w-[200px]"
          />
          <Select onValueChange={v => setStatus(v)} value={status}>
            <SelectTrigger className="w-[120px]">
              <SelectValue placeholder="Status" />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                <SelectItem value="all">
                  {t('search.status.all', { ns: 'workspace' })}
                </SelectItem>
                <SelectItem value="normal">
                  {t('search.status.normal', { ns: 'workspace' })}
                </SelectItem>
                <SelectItem value="archive">
                  {t('search.status.archive', { ns: 'workspace' })}
                </SelectItem>
              </SelectGroup>
            </SelectContent>
          </Select>
          <Button variant="outline" onClick={reset}>
            {t('reset', { ns: 'common' })}
            <X className="ml-2 h-4 w-4" color="red" />
          </Button>
        </div>

        <StandardTable
          pageIndex={pageIndex}
          pageSize={pageSize}
          setPaginationAction={setPagination}
          columns={columns}
          loading={isFetching}
          totalCount={workspaces.pagination?.totalCount ?? 0}
          summaryDescription={t('workspaceFound', {
            ns: 'workspace',
            count: workspaces.pagination?.totalCount ?? 0,
          })}
          data={workspaces.data ?? []}
          pageCount={workspaces.pagination?.totalPages ?? 0}
        />
      </div>
    </>
  )
}
