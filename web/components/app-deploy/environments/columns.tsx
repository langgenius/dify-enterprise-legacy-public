'use client'

import type { ColumnDef } from '@tanstack/react-table'
import type { TFunction } from 'i18next'
import Link from 'next/link'
import type { Environment, EnvironmentActivity } from '@/services/environments'
import { environmentFailure, environmentStatusFilter } from '@/services/environments'
import {
  NO_VALUE,
  formatCount,
  formatCpuAllocation,
  formatErrorRate,
} from './environment-metrics'
import { ModeBadge, StatusBadge } from './badges'
import { failedDeploymentHistoryHref } from './deployment-detail-utils'
import { EnvironmentActionsMenu } from './environment-actions'

export function getEnvironmentColumns(t: TFunction, activity: Map<string, EnvironmentActivity>): ColumnDef<Environment>[] {
  return [
    {
      accessorKey: 'displayName',
      header: t('columns.name'),
      size: 240,
      cell: ({ row }) => <NameCell environment={row.original} />,
    },
    {
      id: 'appCount',
      header: t('columns.apps'),
      size: 90,
      cell: ({ row }) => {
        const count = activity.get(row.original.id ?? '')?.deployedAppCount
        return <MetricValue value={formatCount(count)} />
      },
    },
    {
      id: 'invocations',
      header: t('columns.invocations'),
      size: 120,
      cell: ({ row }) => <MetricValue value={formatCount(activity.get(row.original.id ?? '')?.invocationCount)} />,
    },
    {
      id: 'errorRate',
      header: t('columns.errorRate'),
      size: 100,
      cell: ({ row }) => <MetricValue value={formatErrorRate(activity.get(row.original.id ?? ''))} />,
    },
    {
      id: 'failedDeployments',
      header: t('columns.failedDeployments'),
      size: 140,
      cell: ({ row }) => <FailedDeploymentsCell
        environment={row.original}
        count={activity.get(row.original.id ?? '')?.failedDeploymentCount}
      />,
    },
    {
      accessorKey: 'status',
      header: t('columns.status'),
      size: 120,
      cell: ({ row }) => <StatusCell environment={row.original} />,
    },
    {
      accessorKey: 'mode',
      header: t('columns.mode'),
      size: 110,
      cell: ({ row }) => <ModeBadge mode={row.original.mode} />,
    },
    {
      accessorKey: 'cpuPoolMillicores',
      header: t('columns.cpu'),
      size: 120,
      cell: ({ row }) => <span className="whitespace-nowrap tabular-nums">{formatCpuAllocation(row.original)}</span>,
    },
    {
      accessorKey: 'namespace',
      header: t('columns.namespace'),
      size: 150,
      cell: ({ row }) => row.original.namespace
        ? <span className="font-mono text-xs">{row.original.namespace}</span>
        : NO_VALUE,
    },
    {
      id: 'actions',
      size: 56,
      cell: ({ row }) => <EnvironmentActionsMenu environment={row.original} />,
    },
  ]
}

function MetricValue({ value }: { value: string | undefined }) {
  if (!value)
    return <span className="text-muted-foreground">{NO_VALUE}</span>
  return <span className="tabular-nums">{value}</span>
}

// A failed deployment is the one figure on this row an operator has to act on,
// so it links straight to the records that explain it.
function FailedDeploymentsCell({ environment, count }: {
  environment: Environment
  count: number | undefined
}) {
  if (!count)
    return <span className="text-muted-foreground">{NO_VALUE}</span>

  return (
    <Link
      href={failedDeploymentHistoryHref(environment.id)}
      className="font-medium text-destructive tabular-nums hover:underline"
      onClick={event => event.stopPropagation()}
      onKeyDown={event => event.stopPropagation()}
    >
      {count.toLocaleString()}
    </Link>
  )
}

function NameCell({ environment }: { environment: Environment }) {
  return (
    <div className="space-y-1">
      <div className="flex items-center gap-2">
        <Link
          href={`/dashboard/environments/${environment.id}`}
          className="font-medium hover:underline"
          onClick={event => event.stopPropagation()}
          onKeyDown={event => event.stopPropagation()}
        >
          {environment.displayName}
        </Link>
      </div>
      {environment.description
        ? <p className="max-w-72 truncate text-xs text-muted-foreground">{environment.description}</p>
        : null}
    </div>
  )
}

function StatusCell({ environment }: { environment: Environment }) {
  const status = environmentStatusFilter(environment.status)
  if (!status)
    return null
  return <StatusBadge status={status} failure={environmentFailure(environment)} />
}
