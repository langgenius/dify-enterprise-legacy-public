'use client'
import type {
  ColumnDef,
  OnChangeFn,
  PaginationState,
  Row,
} from '@tanstack/react-table'
import {
  flexRender,
  getCoreRowModel,
  getExpandedRowModel,
  getFilteredRowModel,
  getPaginationRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { Fragment, useCallback, useEffect, useState } from 'react'

import {
  DoubleArrowLeftIcon,
  DoubleArrowRightIcon,
} from '@radix-ui/react-icons'
import { ChevronDown, ChevronLeftIcon, ChevronRightIcon } from 'lucide-react'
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
import { Badge } from '@/components/ui/badge'
import { usePluginManageStore } from './store'

type DataTableProps<TData, TValue> = {
  loading: boolean
  pageIndex: number
  pageSize: number
  setPaginationAction: OnChangeFn<PaginationState>
  columns: ColumnDef<TData, TValue>[]
  data: TData[]
  totalCount: number
  pageSizeOptions?: number[]
  pageCount: number
}

export function PluginManageTable<TData, TValue>({
  loading,
  pageIndex,
  pageSize,
  setPaginationAction: setPagination,
  columns,
  data,
  totalCount,
  pageCount,
  pageSizeOptions = [10, 20, 30, 40, 50],
}: DataTableProps<TData, TValue>) {
  const { t } = useTranslation()
  const features = usePluginManageStore(s => s.features)
  const isShowPod = features.metrics?.enabled
  const [displayedData, setDisplayedData] = useState(data.map((item: any) => {
    const plugins = item.plugins
    const slicedPlugins = plugins!.slice(0, 5)
    if (plugins!.length > 5) {
      const loadMoreItem = {
        id: 'load_more',
        pluginId: item.pluginId,
        pluginName: 'load_more',
        pluginIcon: '',
        displayName: 'load_more',
        pluginVersion: 'load_more',
        createdAt: '',
        updatedAt: '',
        allocateWorkspaces: [],
        usedWorkspaces: [],
        customerModelName: '',
        customerModelType: '',
        isAllTenant: false,
      }
      slicedPlugins.push(loadMoreItem)
    }
    return {
      ...item,
      displayedData: slicedPlugins,
    }
  }))
  useEffect(() => {
    setDisplayedData(data.map((item: any) => {
      const plugins = item.plugins
      const slicedPlugins = plugins!.slice(0, 5)
      if (plugins!.length > 5) {
        const loadMoreItem = {
          id: 'load_more',
          pluginId: item.pluginId,
          pluginName: 'load_more',
          pluginIcon: '',
          displayName: 'load_more',
          pluginVersion: 'load_more',
          createdAt: '',
          updatedAt: '',
          allocateWorkspaces: [],
          usedWorkspaces: [],
          customerModelName: '',
          customerModelType: '',
          isAllTenant: false,
        }
        slicedPlugins.push(loadMoreItem)
      }
      return {
        ...item,
        displayedData: slicedPlugins,
      }
    }))
  }, [data])
  const table = useReactTable({
    data: displayedData,
    columns,
    defaultColumn: {
      size: Number.POSITIVE_INFINITY,
      minSize: 0,
      maxSize: Number.POSITIVE_INFINITY,
    },
    pageCount: pageCount ?? -1,
    getSubRows: (row) => {
      return (row as any).displayedData
    },
    getCoreRowModel: getCoreRowModel(),
    getExpandedRowModel: getExpandedRowModel(),
    getFilteredRowModel: getFilteredRowModel(),
    state: {
      pagination: {
        pageIndex,
        pageSize,
      },
      expanded: true,
    },
    onPaginationChange: setPagination,
    getPaginationRowModel: getPaginationRowModel(),
    manualPagination: true,
    manualFiltering: true,
  })
  useEffect(() => {
    table.getAllColumns().forEach((column) => {
      if (column.id === 'pod')
        column.toggleVisibility(isShowPod)
    })
  }, [table, isShowPod])

  const getWidth = (size: number) => {
    if (size === Number.POSITIVE_INFINITY)
      return 'auto'
    return size
  }

  const renderTableRow = useCallback((row: Row<any>) => {
    if (row.original.id === 'load_more') {
      return <TableRow
        key={row.id}
      >
        <TableCell key={`${row.id}_load_more`} colSpan={row.getVisibleCells().length}>
          <Button variant='ghost' size='sm' onClick={() => {
            setDisplayedData((prev) => {
              const pluginId = (row.original as any).pluginId
              return prev.map((item) => {
                if (item.pluginId === pluginId) {
                  return {
                    ...item,
                    displayedData: item.plugins,
                  }
                }
                return item
              })
            })
          }}>{t('loadMore', { ns: 'common' })}<ChevronDown /></Button>
        </TableCell>
      </TableRow>
    }
    else {
      return <TableRow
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
    }
  }, [t, setDisplayedData])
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
            {table.getRowModel().rows?.length
              ? (
                table.getRowModel().rows.map((row) => {
                  return <Fragment key={row.id}>
                    {row.depth === 0 ? (
                      <TableRow className='bg-muted/50' key={`${row.id}_expanded`}>
                        <TableCell colSpan={row.getVisibleCells().length}>
                          <div className='flex items-center gap-x-4'>
                            <span>{row.original.pluginName || row.original.pluginId}</span>
                            <Badge variant='outline' className='px-1 py-0.5 text-2xs leading-3 font-medium text-primary/90 uppercase'>{row.original.category}</Badge>
                          </div>
                        </TableCell>
                      </TableRow>
                    )
                      : renderTableRow(row)}
                  </Fragment>
                },
                ))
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
        <ScrollBar orientation="horizontal" />
      </ScrollArea>

      <div className="mt-2 flex flex-col items-center justify-end gap-2 space-x-2 sm:flex-row">
        <div className="flex w-full items-center justify-between">
          <div className="flex-1 system-sm text-muted-foreground">
            {t('pluginsFound', {
              ns: 'pluginManage',
              count: totalCount,
            })}
          </div>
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
          <div className="flex items-center justify-end system-sm font-medium">
            {t('pageOf', {
              ns: 'common',
              page: table.getState().pagination.pageIndex + 1,
              total: table.getPageCount(),
            })}
          </div>
          <div className="flex items-center space-x-2">
            <Button
              aria-label="Go to first page"
              variant="outline"
              className="hidden h-8 w-8 p-0 lg:flex"
              onClick={() => table.setPageIndex(0)}
              disabled={!table.getCanPreviousPage()}
            >
              <DoubleArrowLeftIcon className="h-4 w-4" aria-hidden="true" />
            </Button>
            <Button
              aria-label="Go to previous page"
              variant="outline"
              className="h-8 w-8 p-0"
              onClick={() => table.previousPage()}
              disabled={!table.getCanPreviousPage()}
            >
              <ChevronLeftIcon className="h-4 w-4" aria-hidden="true" />
            </Button>
            <Button
              aria-label="Go to next page"
              variant="outline"
              className="h-8 w-8 p-0"
              onClick={() => table.nextPage()}
              disabled={!table.getCanNextPage()}
            >
              <ChevronRightIcon className="h-4 w-4" aria-hidden="true" />
            </Button>
            <Button
              aria-label="Go to last page"
              variant="outline"
              className="hidden h-8 w-8 p-0 lg:flex"
              onClick={() => table.setPageIndex(table.getPageCount() - 1)}
              disabled={!table.getCanNextPage()}
            >
              <DoubleArrowRightIcon className="h-4 w-4" aria-hidden="true" />
            </Button>
          </div>
        </div>
      </div>
    </>
  )
}
