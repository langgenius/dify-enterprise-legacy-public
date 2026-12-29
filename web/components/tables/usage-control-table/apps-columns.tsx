'use client'

import type { ColumnDef } from '@tanstack/react-table'
import type { TFunction } from 'i18next'
import { ChevronDownIcon, ChevronUpIcon } from 'lucide-react'
import type { AppInGroup, AppStatus, AppsSortState, SortField } from '@/types/usage-control'

function formatTokenAmount(value: number): string {
  if (value === 0) return '0'

  if (value >= 1e9) {
    const v = value / 1e9
    return `${v % 1 === 0 ? v.toFixed(0) : v.toFixed(1)}B`
  }

  if (value >= 1e6) {
    const v = value / 1e6
    return `${v % 1 === 0 ? v.toFixed(0) : v.toFixed(1)}M`
  }

  if (value >= 1e3) {
    const v = value / 1e3
    return `${v % 1 === 0 ? v.toFixed(0) : v.toFixed(1)}K`
  }

  return value.toLocaleString('en-US')
}

export const getAppsColumns = (
  t: TFunction,
  sortState: AppsSortState,
  onSort: (field: SortField) => void,
  onRemoveApp?: (app: AppInGroup) => void,
): ColumnDef<AppInGroup>[] => {
  const columns: ColumnDef<AppInGroup>[] = [
    {
      accessorKey: 'name',
      header: t('table.AppName', { ns: 'usageControl' }),
      cell: ({ row }) => {
        const name = row.getValue('name') as string
        return <span className="font-medium text-[rgb(53,64,81)]">{name}</span>
      },
    },
    {
      accessorKey: 'workspace',
      header: t('table.Workspace', { ns: 'usageControl' }),
      cell: ({ row }) => {
        const workspace = row.getValue('workspace') as string
        return <span className="font-medium text-[rgb(102,111,131)]">{workspace}</span>
      },
    },
    {
      accessorKey: 'status',
      header: t('table.AppStatus', { ns: 'usageControl' }),
      cell: ({ row }) => {
        const status = row.getValue('status') as AppStatus
        return renderAppStatus(status, t)
      },
    },
    {
      accessorKey: 'tokenUsage',
      header: () => (
        <SortableHeader
          label={t('table.AppTokenUsage', { ns: 'usageControl' })}
          field="tokenUsage"
          sortState={sortState}
          onSort={onSort}
        />
      ),
      cell: ({ row }) => {
        const tokenUsage = row.getValue('tokenUsage') as number
        return <span className="font-medium text-[rgb(102,111,131)]">{formatTokenAmount(tokenUsage)}</span>
      },
    },
    {
      accessorKey: 'rpm',
      header: () => (
        <SortableHeader
          label={t('table.AppRpm', { ns: 'usageControl' })}
          field="rpm"
          sortState={sortState}
          onSort={onSort}
        />
      ),
      cell: ({ row }) => {
        const rpm = row.getValue('rpm') as number
        return <span className="font-medium text-[rgb(102,111,131)]">{rpm}</span>
      },
    },
    {
      accessorKey: 'concurrency',
      header: () => (
        <SortableHeader
          label={t('table.AppConcurrency', { ns: 'usageControl' })}
          field="concurrency"
          sortState={sortState}
          onSort={onSort}
        />
      ),
      cell: ({ row }) => {
        const concurrency = row.getValue('concurrency') as number
        return <span className="font-medium text-[rgb(102,111,131)]">{concurrency}</span>
      },
    },
    {
      accessorKey: 'action',
      header: t('table.AppAction', { ns: 'usageControl' }),
      cell: ({ row }) => {
        const app = row.original
        return (
          <button
            className="cursor-pointer border-b border-transparent text-sm text-[rgb(147,147,147)] hover:border-[rgb(237,119,119)] hover:text-[rgb(237,119,119)]"
            onClick={() => onRemoveApp?.(app)}
          >
            {t('table.Remove', { ns: 'usageControl' })}
          </button>
        )
      },
    },
  ]

  return columns
}

function SortableHeader({
  label,
  field,
  sortState,
  onSort,
}: {
  label: string
  field: SortField
  sortState: AppsSortState
  onSort: (field: SortField) => void
}) {
  const isAsc = sortState.field === field && sortState.order === 'asc'
  const isDesc = sortState.field === field && sortState.order === 'desc'

  return (
    <button
      className="flex cursor-pointer items-center gap-1"
      onClick={() => onSort(field)}
    >
      <span>{label}</span>
      <span className="flex flex-col">
        <ChevronUpIcon className={`h-3 w-3 ${isAsc ? 'text-foreground' : 'text-muted-foreground/40'}`} />
        <ChevronDownIcon className={`-mt-1 h-3 w-3 ${isDesc ? 'text-foreground' : 'text-muted-foreground/40'}`} />
      </span>
    </button>
  )
}

function renderAppStatus(status: AppStatus, t: TFunction) {
  const statusConfig: Record<AppStatus, { text: string }>
    = {
      unpublished: {
        text: t('table.status.unpublished', { ns: 'usageControl' }),
      },
      published: {
        text: t('table.status.published', { ns: 'usageControl' }),
      },
      deleted: {
        text: t('table.status.deleted', { ns: 'usageControl' }),
      },
    }

  const { text } = statusConfig[status] || { text: status }
  return <span className="font-medium text-gray-500">{text}</span>
}
