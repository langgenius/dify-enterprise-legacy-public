'use client'
import type {
  ColumnDef,
  OnChangeFn,
  PaginationState,
  Table as ReactTable,
} from '@tanstack/react-table'
import {
  flexRender,
  getCoreRowModel,
  getFilteredRowModel,
  getPaginationRowModel,
  useReactTable,
} from '@tanstack/react-table'

import {
  DoubleArrowLeftIcon,
  DoubleArrowRightIcon,
} from '@radix-ui/react-icons'
import { ChevronLeftIcon, ChevronRightIcon } from 'lucide-react'
import type { KeyboardEvent, ReactNode } from 'react'
import { Fragment, useId } from 'react'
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
import Loading from '../loading'
import { cn } from '@/lib/utils'

type BaseTableProps<TData, TValue> = {
  columns: ColumnDef<TData, TValue>[];
  data: TData[];
  loading?: boolean;
  // The rows on screen answer a previous query while the next one is in
  // flight: they stay visible but are covered, so nobody acts on a stale row.
  refreshing?: boolean;
  summaryDescription?: ReactNode;
  emptyDescription?: string;
  className?: string;
  fixedLayout?: boolean;
  onRowClick?: (row: TData) => void;
  isRowClickable?: (row: TData) => boolean;
  // Returning content unfolds a full-width panel under the row. The caller
  // keeps the open/closed state, so a row with nothing to unfold returns
  // nothing and stays a plain row.
  renderExpandedRow?: (row: TData) => ReactNode;
  // An expander cell reads this off table meta. Passing it to the column
  // factory instead would mint a new column set on every open and close, which
  // react-table reads as a column change and remounts every cell for.
  expandedId?: string;
}

type SurfaceProps<TData, TValue> = Pick<
  BaseTableProps<TData, TValue>,
  | 'columns'
  | 'loading'
  | 'refreshing'
  | 'emptyDescription'
  | 'className'
  | 'fixedLayout'
  | 'onRowClick'
  | 'isRowClickable'
  | 'renderExpandedRow'
> & {
  table: ReactTable<TData>;
}

type PaginationProps = {
  showPagination?: true;
  pageIndex: number;
  pageSize: number;
  setPaginationAction: OnChangeFn<PaginationState>;
  totalCount: number;
  pageCount: number;
  pageSizeOptions?: number[];
}

type NoPaginationProps = {
  showPagination: false;
  pageIndex?: number;
  pageSize?: number;
  setPaginationAction?: OnChangeFn<PaginationState>;
  totalCount?: number;
  pageCount?: number;
  pageSizeOptions?: number[];
}

type DataTableProps<TData, TValue> = BaseTableProps<TData, TValue>
  & (PaginationProps | NoPaginationProps)

export type CursorPage = 'first' | 'previous' | 'next' | 'last'

type CursorTableProps<TData, TValue> = BaseTableProps<TData, TValue> & {
  pageNumber: number;
  pageCount: number;
  pageSize: number;
  hasPreviousPage: boolean;
  hasNextPage: boolean;
  onPageChange: (page: CursorPage) => void;
  onPageSizeChange?: (pageSize: number) => void;
  pageSizeOptions?: number[];
}

const defaultPageSizeOptions = [10, 20, 30, 40, 50]

function getWidth(size: number) {
  if (size === Number.POSITIVE_INFINITY) return 'auto'
  return size
}

function TableSurface<TData, TValue>({
  table,
  columns,
  loading,
  refreshing,
  emptyDescription,
  className,
  fixedLayout,
  onRowClick,
  isRowClickable,
  renderExpandedRow,
}: SurfaceProps<TData, TValue>) {
  const { t } = useTranslation()

  // Without a floor the table is capped at the viewport width, and the auto
  // layout pays for it by crushing whichever column can shrink — a cell whose
  // content cannot shrink with it then spills over the next column. In
  // fixedLayout, also reserve minSize for auto-sized columns so they do not
  // collapse to 0px when the viewport is narrower than the table.
  const declaredWidth = table.getAllColumns().reduce((total, column) => {
    const size = column.getSize()
    if (size === Number.POSITIVE_INFINITY)
      return total + (fixedLayout ? column.columnDef.minSize ?? 0 : 0)
    return total + size
  }, 0)

  const handleRowKeyDown = (
    event: KeyboardEvent<HTMLTableRowElement>,
    row: TData,
  ) => {
    if (
      !onRowClick
      || isRowClickable?.(row) === false
      || (event.key !== 'Enter' && event.key !== ' ')
    )
      return
    event.preventDefault()
    onRowClick(row)
  }

  return (
    <div className="relative" aria-busy={refreshing || undefined}>
      <ScrollArea
        className={cn('h-[calc(100vh-340px)] rounded-md border', className)}
      >
        <Table
          allowScroll={false}
          className={cn(fixedLayout && 'table-fixed')}
          style={declaredWidth ? { minWidth: declaredWidth } : undefined}
        >
          <TableHeader className="sticky top-0 z-10 bg-background shadow-xs">
            {table.getHeaderGroups().map(headerGroup => (
              <TableRow key={headerGroup.id}>
                {headerGroup.headers.map((header) => {
                  return (
                    <TableHead
                      key={header.id}
                      style={{ width: getWidth(header.getSize()) }}
                    >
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
            {table.getRowModel().rows?.length ? (
              table.getRowModel().rows.map((row) => {
                const rowClickable
                  = Boolean(onRowClick)
                  && isRowClickable?.(row.original) !== false
                const expandedRow = renderExpandedRow?.(row.original)
                return (
                  <Fragment key={row.id}>
                    <TableRow
                      data-state={row.getIsSelected() && 'selected'}
                      className={cn(rowClickable && 'cursor-pointer')}
                      tabIndex={rowClickable ? 0 : undefined}
                      onClick={
                        rowClickable
                          ? () => onRowClick?.(row.original)
                          : undefined
                      }
                      onKeyDown={
                        rowClickable
                          ? event => handleRowKeyDown(event, row.original)
                          : undefined
                      }
                    >
                      {row.getVisibleCells().map(cell => (
                        <TableCell
                          key={cell.id}
                          style={{ width: getWidth(cell.column.getSize()) }}
                        >
                          {flexRender(
                            cell.column.columnDef.cell,
                            cell.getContext(),
                          )}
                        </TableCell>
                      ))}
                    </TableRow>
                    {expandedRow ? (
                      <TableRow className="bg-muted/40 hover:bg-muted/40">
                        <TableCell colSpan={columns.length}>
                          {expandedRow}
                        </TableCell>
                      </TableRow>
                    ) : null}
                  </Fragment>
                )
              })
            ) : (
              <TableRow>
                <TableCell
                  colSpan={columns.length}
                  className="h-24 text-center"
                >
                  {loading ? (
                    <Loading />
                  ) : (
                    emptyDescription || t('noResult', { ns: 'common' })
                  )}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
        <ScrollBar orientation="horizontal" />
      </ScrollArea>
      {refreshing && table.getRowModel().rows.length > 0 ? (
        <div
          data-testid="table-refreshing"
          className="absolute inset-0 z-20 flex items-center justify-center rounded-md bg-background/60"
        >
          <Loading />
        </div>
      ) : null}
    </div>
  )
}

export function PaginationBar({
  summaryDescription,
  pageSize,
  pageSizeOptions,
  onPageSizeChange,
  pageNumber,
  pageCount,
  hasPreviousPage,
  hasNextPage,
  onPageChange,
}: {
  summaryDescription?: ReactNode;
  pageSize: number;
  pageSizeOptions?: number[];
  onPageSizeChange?: (pageSize: number) => void;
  pageNumber: number;
  pageCount: number;
  hasPreviousPage: boolean;
  hasNextPage: boolean;
  onPageChange: (page: CursorPage) => void;
}) {
  const { t } = useTranslation()
  const pageSizeId = useId()

  return (
    <div className="mt-2 flex flex-col items-center justify-end gap-2 space-x-2 sm:flex-row">
      <div className="flex w-full items-center justify-between gap-2">
        <div className="flex-1 text-sm text-muted-foreground">
          {summaryDescription}
        </div>
        {onPageSizeChange && (
          <div className="flex flex-col items-center gap-4 sm:flex-row sm:gap-6 lg:gap-8">
            <div className="flex items-center space-x-2">
              <label htmlFor={pageSizeId} className="text-sm font-medium whitespace-nowrap">
                {t('rowsPerPage', { ns: 'common' })}
              </label>
              <Select
                value={`${pageSize}`}
                onValueChange={value => onPageSizeChange(Number(value))}
              >
                <SelectTrigger id={pageSizeId} size="sm">
                  <SelectValue placeholder={pageSize} />
                </SelectTrigger>
                <SelectContent side="top">
                  {(pageSizeOptions ?? defaultPageSizeOptions).map(option => (
                    <SelectItem key={option} value={`${option}`}>
                      {option}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>
        )}
      </div>
      <div className="flex w-full items-center justify-between gap-2 sm:justify-end">
        <div className="flex items-center justify-end text-sm font-medium">
          {t('pageOf', {
            ns: 'common',
            page: pageNumber,
            total: pageCount,
          })}
        </div>
        <div className="flex items-center space-x-2">
          <Button
            aria-label="Go to first page"
            variant="outline"
            className="hidden h-8 w-8 p-0 lg:flex"
            onClick={() => onPageChange('first')}
            disabled={!hasPreviousPage}
          >
            <DoubleArrowLeftIcon className="h-4 w-4" aria-hidden="true" />
          </Button>
          <Button
            aria-label="Go to previous page"
            variant="outline"
            className="h-8 w-8 p-0"
            onClick={() => onPageChange('previous')}
            disabled={!hasPreviousPage}
          >
            <ChevronLeftIcon className="h-4 w-4" aria-hidden="true" />
          </Button>
          <Button
            aria-label="Go to next page"
            variant="outline"
            className="h-8 w-8 p-0"
            onClick={() => onPageChange('next')}
            disabled={!hasNextPage}
          >
            <ChevronRightIcon className="h-4 w-4" aria-hidden="true" />
          </Button>
          <Button
            aria-label="Go to last page"
            variant="outline"
            className="hidden h-8 w-8 p-0 lg:flex"
            onClick={() => onPageChange('last')}
            disabled={!hasNextPage}
          >
            <DoubleArrowRightIcon className="h-4 w-4" aria-hidden="true" />
          </Button>
        </div>
      </div>
    </div>
  )
}

export function StandardTable<TData, TValue>({
  columns,
  data,
  loading,
  refreshing,
  summaryDescription,
  emptyDescription,
  onRowClick,
  isRowClickable,
  renderExpandedRow,
  expandedId,
  ...props
}: DataTableProps<TData, TValue>) {
  const showPagination = props.showPagination ?? true

  const pageIndex = showPagination ? (props as PaginationProps).pageIndex : 0
  const pageSize = showPagination ? (props as PaginationProps).pageSize : 10
  const setPagination = showPagination
    ? (props as PaginationProps).setPaginationAction
    : undefined
  const pageCount = showPagination ? (props as PaginationProps).pageCount : -1
  const pageSizeOptions
    = (showPagination && (props as PaginationProps).pageSizeOptions)
    || defaultPageSizeOptions

  const table = useReactTable({
    data,
    columns,
    defaultColumn: {
      size: Number.POSITIVE_INFINITY,
      minSize: 0,
      maxSize: Number.POSITIVE_INFINITY,
    },
    pageCount: pageCount ?? -1,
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
    meta: { expandedId },
  })

  return (
    <>
      <TableSurface
        table={table}
        columns={columns}
        loading={loading}
        refreshing={refreshing}
        emptyDescription={emptyDescription}
        className={props.className}
        fixedLayout={props.fixedLayout}
        onRowClick={onRowClick}
        isRowClickable={isRowClickable}
        renderExpandedRow={renderExpandedRow}
      />
      {showPagination && (
        <PaginationBar
          summaryDescription={summaryDescription}
          pageSize={table.getState().pagination.pageSize}
          pageSizeOptions={pageSizeOptions}
          onPageSizeChange={size => table.setPageSize(size)}
          pageNumber={table.getState().pagination.pageIndex + 1}
          pageCount={table.getPageCount()}
          hasPreviousPage={table.getCanPreviousPage()}
          hasNextPage={table.getCanNextPage()}
          onPageChange={(page) => {
            if (page === 'first') table.setPageIndex(0)
            else if (page === 'previous') table.previousPage()
            else if (page === 'next') table.nextPage()
            else table.setPageIndex(table.getPageCount() - 1)
          }}
        />
      )}
    </>
  )
}

// CursorTable is StandardTable against a keyset-paginated endpoint. Where a
// page lands is a token the server handed back rather than an offset this
// component can compute, so every move is reported to the caller instead.
export function CursorTable<TData, TValue>({
  columns,
  data,
  loading,
  refreshing,
  summaryDescription,
  emptyDescription,
  className,
  fixedLayout,
  onRowClick,
  isRowClickable,
  renderExpandedRow,
  expandedId,
  pageNumber,
  pageCount,
  pageSize,
  hasPreviousPage,
  hasNextPage,
  onPageChange,
  onPageSizeChange,
  pageSizeOptions = defaultPageSizeOptions,
}: CursorTableProps<TData, TValue>) {
  const table = useReactTable({
    data,
    columns,
    defaultColumn: {
      size: Number.POSITIVE_INFINITY,
      minSize: 0,
      maxSize: Number.POSITIVE_INFINITY,
    },
    getCoreRowModel: getCoreRowModel(),
    getFilteredRowModel: getFilteredRowModel(),
    manualPagination: true,
    manualFiltering: true,
    meta: { expandedId },
  })

  return (
    <>
      <TableSurface
        table={table}
        columns={columns}
        loading={loading}
        refreshing={refreshing}
        emptyDescription={emptyDescription}
        className={className}
        fixedLayout={fixedLayout}
        onRowClick={onRowClick}
        isRowClickable={isRowClickable}
        renderExpandedRow={renderExpandedRow}
      />
      <PaginationBar
        summaryDescription={summaryDescription}
        pageSize={pageSize}
        pageSizeOptions={pageSizeOptions}
        onPageSizeChange={onPageSizeChange}
        pageNumber={pageNumber}
        pageCount={pageCount}
        hasPreviousPage={hasPreviousPage}
        hasNextPage={hasNextPage}
        onPageChange={onPageChange}
      />
    </>
  )
}
