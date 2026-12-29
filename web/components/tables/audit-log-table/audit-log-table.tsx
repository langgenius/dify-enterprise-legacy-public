'use client'
import type {
  ColumnDef,
  OnChangeFn,
  PaginationState,
} from '@tanstack/react-table'
import {
  flexRender,
  getCoreRowModel,
  getFilteredRowModel,
  getPaginationRowModel,
  useReactTable,
} from '@tanstack/react-table'

import { ChevronLeftIcon, ChevronRightIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ScrollArea, ScrollBar } from '@/components/ui/scroll-area'
import Loading from '@/components/loading'
import { getAuditLogMaxSearchInterval } from '@/config'

type DataTableProps<TData, TValue> = {
  pageIndex: number
  pageSize: number
  setPagination: OnChangeFn<PaginationState>
  columns: ColumnDef<TData, TValue>[]
  data: TData[]
  loading?: boolean
  pageSizeOptions?: number[]
  hasNextPage?: boolean
  hasPrevPage?: boolean
  isSearchRangeTooLong?: boolean
  onShowDownloadDialogClick?: () => void
}

export function AuditLogTable<TData, TValue>({
  pageIndex,
  pageSize,
  setPagination,
  columns,
  data,
  loading,
  hasNextPage,
  hasPrevPage,
  isSearchRangeTooLong = false,
  onShowDownloadDialogClick,
  pageSizeOptions = [10, 20, 30, 40, 50],
}: DataTableProps<TData, TValue>) {
  const { t } = useTranslation()
  const auditLogMaxSearchInterval = getAuditLogMaxSearchInterval()
  const table = useReactTable({
    data,
    columns,
    defaultColumn: {
      size: Number.POSITIVE_INFINITY,
      minSize: 0,
      maxSize: Number.POSITIVE_INFINITY,
    },
    pageCount: -1,
    getCoreRowModel: getCoreRowModel(),
    getFilteredRowModel: getFilteredRowModel(),
    state: {
      pagination: {
        pageIndex,
        pageSize,
      },
    },
    onPaginationChange: setPagination,
    getPaginationRowModel: getPaginationRowModel(),
    manualPagination: true,
    manualFiltering: true,
    initialState: {
      columnVisibility: {
        name: false,
      },
    },
  })
  const getWidth = (size: number) => {
    if (size === Number.POSITIVE_INFINITY)
      return 'auto'
    return size
  }
  return (
    <>
      <ScrollArea className="h-[calc(80vh-180px)] rounded-md border">
        <Table allowScroll={false}>
          <TableHeader className='sticky top-0 z-10 bg-background shadow-xs'>
            {table.getHeaderGroups().map(headerGroup => (
              <TableRow key={headerGroup.id}>
                {headerGroup.headers.map((header) => {
                  return (
                    <TableHead key={header.id} style={{ width: getWidth(header.getSize()) }}>
                      {header.isPlaceholder
                        ? null
                        : flexRender(
                          header.column.columnDef.header,
                          header.getContext(),
                        )}
                    </TableHead>
                  )
                })}
              </TableRow>
            ))}
          </TableHeader>
          <TableBody>
            {isSearchRangeTooLong ? (
              <TableRow>
                <TableCell
                  colSpan={columns.length}
                  className="h-24 text-center"
                >
                  <p>{t('download.tip', {
                    ns: 'auditLog',
                    count: auditLogMaxSearchInterval,
                  })}</p>
                  <div className='mt-2 flex items-center justify-center'>
                    <p>{t('download.tip2', { ns: 'auditLog' })}</p>
                    <Button type='button' variant='link' onClick={onShowDownloadDialogClick}>{t('download.button', { ns: 'auditLog' })}</Button>
                    <p>{t('download.tip3', { ns: 'auditLog' })}</p>
                  </div>
                </TableCell>
              </TableRow>
            ) : table.getRowModel().rows?.length
              ? (
                table.getRowModel().rows.map(row => (
                  <TableRow
                    key={row.id}
                    data-state={row.getIsSelected() && 'selected'}
                  >
                    {row.getVisibleCells().map(cell => (
                      <TableCell key={cell.id} style={{ width: getWidth(cell.column.getSize()) }}>
                        {flexRender(
                          cell.column.columnDef.cell,
                          cell.getContext(),
                        )}
                      </TableCell>
                    ))}
                  </TableRow>
                ))
              )
              : (
                <TableRow>
                  <TableCell
                    colSpan={columns.length}
                    className="h-24 text-center"
                  >
                    {loading ? <Loading /> : t('noResult', { ns: 'common' })}
                  </TableCell>
                </TableRow>
              )}
          </TableBody>
        </Table>
        <ScrollBar orientation='horizontal' />
      </ScrollArea >

      <div className="flex flex-col items-center justify-end gap-2 space-x-2 sm:flex-row">
        <div className="flex w-full items-center justify-between">
          <div className="flex-1 text-sm text-muted-foreground"></div>
          <div className="flex flex-col items-center gap-4 sm:flex-row sm:gap-6 lg:gap-8">
            <div className="flex items-center space-x-2">
              <p className="text-sm font-medium whitespace-nowrap">
                {t('rowsPerPage', { ns: 'common' })}
              </p>
              <Select
                value={`${table.getState().pagination.pageSize}`}
                onValueChange={(value) => {
                  table.setPageSize(Number(value))
                }}
              >
                <SelectTrigger size='sm'>
                  <SelectValue
                    placeholder={table.getState().pagination.pageSize}
                  />
                </SelectTrigger>
                <SelectContent side="top">
                  {pageSizeOptions.map(pageSize => (
                    <SelectItem key={pageSize} value={`${pageSize}`}>
                      {pageSize}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>
        </div>
        <div className="flex w-full items-center justify-between gap-2 sm:justify-end">
          <div className="flex items-center space-x-2">
            <Button
              aria-label="Go to previous page"
              variant="outline"
              className="h-8 w-8 p-0"
              onClick={() => table.previousPage()}
              disabled={!hasPrevPage || !table.getCanPreviousPage()}
            >
              <ChevronLeftIcon className="h-4 w-4" aria-hidden="true" />
            </Button>
            <Button
              aria-label="Go to next page"
              variant="outline"
              className="h-8 w-8 p-0"
              onClick={() => table.nextPage()}
              disabled={!hasNextPage || !table.getCanNextPage()}
            >
              <ChevronRightIcon className="h-4 w-4" aria-hidden="true" />
            </Button>
          </div>
        </div>
      </div>
    </>
  )
}
