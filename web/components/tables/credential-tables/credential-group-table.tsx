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
import React, { Fragment, useCallback, useEffect, useMemo, useState } from 'react'
import {
  DoubleArrowLeftIcon,
  DoubleArrowRightIcon,
} from '@radix-ui/react-icons'
import { ChevronDown, ChevronLeftIcon, ChevronRightIcon, PlusCircle } from 'lucide-react'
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
import type { ListCredentialGroupByPluginItem } from '@/server/api/plugin_manager'
import Loading from '@/components/loading'
import { type CredentialTableRow, createDisplayedCredentialGroups, isCredentialItem, isDisplayedCredentialGroup, isLoadMoreCredentialRow } from './credential-types'

export type CredentialGroupTableProps<TGroup extends ListCredentialGroupByPluginItem = ListCredentialGroupByPluginItem> = {
  loading: boolean
  pageIndex: number
  pageSize: number
  setPagination: OnChangeFn<PaginationState>
  columns: ColumnDef<CredentialTableRow<TGroup>>[]
  data: TGroup[]
  totalCount: number
  renderCountLabel: (totalCount: number) => React.ReactNode
  pageCount: number
  pageSizeOptions?: number[]
  showHorizontalScrollBar?: boolean
  onAddCredential: (group: TGroup) => void
  renderPlugin: (group: TGroup) => React.ReactNode
}

export function CredentialGroupTable<TGroup extends ListCredentialGroupByPluginItem>({
  loading,
  pageIndex,
  pageSize,
  setPagination,
  columns,
  data,
  totalCount,
  renderCountLabel,
  pageCount,
  pageSizeOptions = [10, 20, 30, 40, 50],
  showHorizontalScrollBar = false,
  onAddCredential,
  renderPlugin,
}: CredentialGroupTableProps<TGroup>) {
  const { t } = useTranslation()
  const [expandedState, setExpandedState] = useState<{
    data: TGroup[],
    ids: Set<string>
  }>()
  useEffect(() => {
    setExpandedState(undefined)
  }, [data])
  const displayedData = useMemo(() => {
    const expandedGroupKeys = expandedState?.data === data ? expandedState.ids : new Set<string>()
    return createDisplayedCredentialGroups(data, expandedGroupKeys)
  }, [data, expandedState])
  const table = useReactTable<CredentialTableRow<TGroup>>({
    data: displayedData,
    columns,
    pageCount: pageCount ?? -1,
    getSubRows: row => isDisplayedCredentialGroup(row) ? row.displayedData : undefined,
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
    initialState: {
      columnVisibility: {
        name: false,
      },
    },
  })

  const handleLoadMore = useCallback((credentialGroupKey: string) => {
    setExpandedState((prev) => {
      const next = new Set(prev?.data === data ? prev.ids : undefined)
      next.add(credentialGroupKey)
      return {
        data,
        ids: next,
      }
    })
  }, [data])

  const renderTableRow = useCallback((row: Row<CredentialTableRow<TGroup>>) => {
    if (!isCredentialItem(row.original))
      return null
    if (isLoadMoreCredentialRow(row.original)) {
      const credentialGroupKey = row.original.credentialGroupKey
      return <TableRow key={row.id}>
        <TableCell key={`${row.id}_load_more`} colSpan={row.getVisibleCells().length}>
          <Button variant='ghost' size='sm' onClick={() => handleLoadMore(credentialGroupKey)}>{t('loadMore', { ns: 'common' })}<ChevronDown /></Button>
        </TableCell>
      </TableRow>
    }
    return <TableRow key={row.id} data-state={row.getIsSelected() && 'selected'}>
      {row.getVisibleCells().map(cell => (
        <TableCell key={cell.id}>
          {flexRender(
            cell.column.columnDef.cell,
            cell.getContext(),
          )}
        </TableCell>
      ))}
    </TableRow>
  }, [handleLoadMore, t])

  return (
    <>
      <ScrollArea className="h-[calc(100vh-390px)] rounded-md border">
        <Table allowScroll={false}>
          <TableHeader className='sticky top-0 z-10 bg-background shadow-xs'>
            {table.getHeaderGroups().map(headerGroup => (
              <TableRow key={headerGroup.id}>
                {headerGroup.headers.map((header) => {
                  return (
                    <TableHead key={header.id}>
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
                    {isDisplayedCredentialGroup(row.original) ? (
                      <TableRow className='bg-muted' key={`${row.id}_expanded`}>
                        <TableCell colSpan={row.getVisibleCells().length - 1}>
                          <div className='flex items-center gap-x-2'>
                            {renderPlugin(row.original)}
                          </div>
                        </TableCell>
                        <TableCell>
                          <Button aria-label={t('table.addCredential', {
                            ns: 'credentials',
                            pluginName: row.original.pluginName || row.original.pluginId,
                          })} variant='ghost' size='icon' className='h-6 w-6' onClick={() => {
                            if (isDisplayedCredentialGroup(row.original))
                              onAddCredential(row.original)
                          }}>
                            <PlusCircle />
                          </Button>
                        </TableCell>
                      </TableRow>
                    )
                      : renderTableRow(row)}
                  </Fragment>
                },
                ))
              : (
                <TableRow>
                  <TableCell colSpan={columns.length} className="h-24 text-center">
                    {loading ? <Loading /> : t('noResult', { ns: 'common' })}
                  </TableCell>
                </TableRow>
              )}
          </TableBody>
        </Table>
        {showHorizontalScrollBar && <ScrollBar orientation="horizontal" />}
      </ScrollArea>

      <div className="flex flex-col items-center justify-end gap-2 space-x-2 py-4 sm:flex-row">
        <div className="flex w-full items-center justify-between">
          <div className="flex-1 system-sm text-muted-foreground">
            {renderCountLabel(totalCount)}
          </div>
          <div className="flex flex-col items-center gap-4 sm:flex-row sm:gap-6 lg:gap-8">
            <div className="flex items-center space-x-2">
              <p className="system-sm font-medium whitespace-nowrap">
                {t('rowsPerPage', { ns: 'common' })}
              </p>
              <Select
                value={`${table.getState().pagination.pageSize}`}
                onValueChange={(value) => {
                  table.setPageSize(Number(value))
                }}
              >
                <SelectTrigger className="h-8 w-[70px]">
                  <SelectValue placeholder={table.getState().pagination.pageSize} />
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
            <Button aria-label="Go to first page" variant="outline" className="hidden h-8 w-8 p-0 lg:flex" onClick={() => table.setPageIndex(0)} disabled={!table.getCanPreviousPage()}>
              <DoubleArrowLeftIcon className="h-4 w-4" aria-hidden="true" />
            </Button>
            <Button aria-label="Go to previous page" variant="outline" className="h-8 w-8 p-0" onClick={() => table.previousPage()} disabled={!table.getCanPreviousPage()}>
              <ChevronLeftIcon className="h-4 w-4" aria-hidden="true" />
            </Button>
            <Button aria-label="Go to next page" variant="outline" className="h-8 w-8 p-0" onClick={() => table.nextPage()} disabled={!table.getCanNextPage()}>
              <ChevronRightIcon className="h-4 w-4" aria-hidden="true" />
            </Button>
            <Button aria-label="Go to last page" variant="outline" className="hidden h-8 w-8 p-0 lg:flex" onClick={() => table.setPageIndex(table.getPageCount() - 1)} disabled={!table.getCanNextPage()}>
              <DoubleArrowRightIcon className="h-4 w-4" aria-hidden="true" />
            </Button>
          </div>
        </div>
      </div>
    </>
  )
}
