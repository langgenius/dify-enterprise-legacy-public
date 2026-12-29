'use client'

import type { ColumnDef } from '@tanstack/react-table'
import type { ResourceGroup } from '@/types/usage-control'
import type { TFunction } from 'i18next'
import Link from 'next/link'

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

export const getColumns = (t: TFunction): ColumnDef<ResourceGroup>[] => {
  const columns: ColumnDef<ResourceGroup>[] = [
    {
      accessorKey: 'name',
      header: t('table.Name', { ns: 'usageControl' }),
      meta: { headerClassName: 'bg-muted' },
      cell: ({ row }) => {
        const name = row.getValue('name') as string
        return <span className="font-medium">{name}</span>
      },
    },
    {
      accessorKey: 'appCount',
      header: t('table.AppCount', { ns: 'usageControl' }),
      cell: ({ row }) => {
        const count = row.getValue('appCount') as number
        return <span>{count} Apps</span>
      },
    },
    {
      accessorKey: 'tokenUsage',
      header: t('table.TokenUsage', { ns: 'usageControl' }),
      cell: ({ row }) => {
        const used = row.original.tokenUsageUsed
        const limit = row.original.tokenUsageLimit
        const policyEnabled = row.original.policyEnabled ?? true
        const percentage = limit > 0 ? Math.min((used / limit) * 100, 100) : 0

        const limitText = policyEnabled ? formatTokenAmount(limit) : t('table.Unlimited', { ns: 'usageControl' })

        const getProgressStyle = () => {
          if (percentage >= 100) return { backgroundColor: 'rgb(239, 68, 68)' }
          if (percentage >= 70) return { backgroundColor: 'rgb(245, 158, 11)' }
          return { backgroundColor: 'rgb(59, 130, 246)' }
        }

        const getBgStyle = () => {
          if (!policyEnabled) return { background: 'repeating-linear-gradient(90deg, #e5e7eb 0px, #e5e7eb 3px, transparent 3px, transparent 6px)' }
          if (percentage >= 70 && percentage < 100) return { backgroundColor: 'rgb(254, 244, 199)' }
          return {}
        }

        const getProgressWidth = () => {
          if (percentage >= 100) return 100
          return percentage
        }

        const showProgressBar = policyEnabled && percentage > 0

        return (
          <div className="flex items-center gap-2">
            <div className="h-1 w-20.5 overflow-hidden rounded-full bg-gray-200" style={getBgStyle()}>
              {showProgressBar && (
                <div
                  className="h-full"
                  style={{
                    width: `${getProgressWidth()}%`,
                    ...getProgressStyle(),
                  }}
                />
              )}
            </div>
            <span className="text-sm text-[rgb(102,111,131)]">{formatTokenAmount(used)} / {limitText}</span>
          </div>
        )
      },
    },
    {
      accessorKey: 'rpmStatus',
      header: t('table.RpmStatus', { ns: 'usageControl' }),
      cell: ({ row }) => {
        const status = row.getValue('rpmStatus') as ResourceGroup['rpmStatus']
        return renderStatusBadge(status, t)
      },
    },
    {
      accessorKey: 'concurrencyStatus',
      header: t('table.ConcurrencyStatus', { ns: 'usageControl' }),
      cell: ({ row }) => {
        const status = row.getValue('concurrencyStatus') as ResourceGroup['concurrencyStatus']
        return renderStatusBadge(status, t)
      },
    },
    {
      accessorKey: 'action',
      header: t('table.Action', { ns: 'usageControl' }),
      cell: ({ row }) => {
        const id = row.original.id
        return (
          <Link href={`/dashboard/usage-control/${id}`}>
            <button className="cursor-pointer text-blue-500
   hover:text-blue-600">
              {t('table.Manage', { ns: 'usageControl' })}
            </button>
          </Link>
        )
      },
    },
  ]

  return columns
}

function renderStatusBadge(status: 'normal' | 'error' | 'throttled' | null, t: TFunction) {
  if (status === null)
    return <span className="text-muted-foreground">-</span>

  const colorClass = {
    normal: 'text-muted-foreground',
    error: 'text-destructive',
    throttled: 'text-destructive',
  }[status]

  const label = t(`table.status.${status}`, { ns: 'usageControl' })

  return <span
    className={colorClass}>{label}</span>
}
