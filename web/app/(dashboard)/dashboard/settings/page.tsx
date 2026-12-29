'use client'
import { useEffect, useState } from 'react'
import type { PaginationState } from '@tanstack/react-table'
import { X } from 'lucide-react'
import { useDebounceFn } from 'ahooks'
import { useTranslation } from 'react-i18next'
import BreadCrumb from '@/components/breadcrumb'
import AddSystemUserDialog from '@/components/tables/system-user-tables/cell/add-user-dialog'
import { getColumns } from '@/components/tables/system-user-tables/columns'
import { Heading } from '@/components/ui/heading'
import { Separator } from '@/components/ui/separator'
import { useSystemUsers } from '@/services/system-users'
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

export default function Page() {
  const { t } = useTranslation()
  const [email, setEmail] = useState<string>('')
  const [status, setStatus] = useState<string>('active')

  const [{ pageIndex, pageSize }, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 10,
  })

  const [emailFilter, setEmailFilter] = useState<string>('')
  const [statusFilter, setStatusFilter] = useState<string>('active')

  const { data: systemUsers, isFetching } = useSystemUsers({
    reverse: true,
    email: emailFilter,
    status: statusFilter,
    pageNumber: pageIndex + 1,
    resultsPerPage: pageSize,
  })

  const { run: updateFilter } = useDebounceFn(
    (value) => {
      const { email, status } = value
      setEmailFilter(email)
      setStatusFilter(status)
    },
    { wait: 500 },
  )

  useEffect(() => {
    updateFilter({
      email,
      status,
    })
  }, [email, status, updateFilter])

  const reset = () => {
    setPagination({
      pageIndex: 0,
      pageSize: 10,
    })
    setEmail('')
    setStatus('active')
  }

  const breadcrumbItems = [{
    title: 'Settings',
    link: '/dashboard/settings',
  }]
  const columns = getColumns().map((column) => {
    if (column.header)
      column.header = t(`table.${column.header}`, { ns: 'settings' }) as string

    return column
  })

  return (
    <>
      <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
        <BreadCrumb items={breadcrumbItems} />

        <div className="flex items-start justify-between">
          <Heading
            title={t('title', { ns: 'settings' })}
            description={t('description', { ns: 'settings' })}
          />

          <AddSystemUserDialog />
        </div>
        <Separator />

        <div className="flex justify-start gap-4">
          <Input
            placeholder={t('search.placeholder', { ns: 'settings' }) as string}
            value={email}
            onChange={event => setEmail(event.target.value)}
            className="w-[200px]"
          />
          <Select onValueChange={setStatus} value={status}>
            <SelectTrigger className="w-[120px]">
              <SelectValue placeholder="Status" />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                <SelectItem value="all">{t('search.all', { ns: 'settings' })}</SelectItem>
                <SelectItem value="active">
                  {t('search.active', { ns: 'settings' })}
                </SelectItem>
                <SelectItem value="banned">
                  {t('search.banned', { ns: 'settings' })}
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
          totalCount={systemUsers.pagination?.totalCount ?? 0}
          summaryDescription={t('usersFound', {
            ns: 'settings',
            count: systemUsers.pagination?.totalCount ?? 0,
          })}
          data={systemUsers.data ?? []}
          pageCount={systemUsers.pagination?.totalPages ?? 0}
        />
      </div>
    </>
  )
}
