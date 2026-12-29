'use client'

import type { ColumnDef } from '@tanstack/react-table'
import type { TFunction } from 'i18next'
import Link from 'next/link'
import { ChevronRight, CircleCheck, CirclePause, CircleX, LoaderCircle } from 'lucide-react'
import { cn } from '@/lib/utils'
import { ReferenceTooltip } from '../reference'
import { workflowVersionName } from '../environments/workflow-version'
import { hasAppRunnerLogDetail } from './log-detail'
import { appRunnerLogSourceLabelKeys } from './source-presentation'
import type {
  AppRunnerLog,
  AppRunnerLogStatus,
  NamedRef,
} from '@/server/api/appdeploy/v1'

const statusLabelKeys: Record<AppRunnerLogStatus, string> = {
  APP_RUNNER_LOG_STATUS_UNSPECIFIED: 'status.unspecified',
  APP_RUNNER_LOG_STATUS_RUNNING: 'status.running',
  APP_RUNNER_LOG_STATUS_SUCCEEDED: 'status.succeeded',
  APP_RUNNER_LOG_STATUS_FAILED: 'status.failed',
  APP_RUNNER_LOG_STATUS_PARTIAL_SUCCEEDED: 'status.partialSucceeded',
  APP_RUNNER_LOG_STATUS_STOPPED: 'status.stopped',
  APP_RUNNER_LOG_STATUS_PAUSED: 'status.paused',
}

const statusPresentation: Record<AppRunnerLogStatus, {
  icon: typeof CircleCheck
  className: string
}> = {
  APP_RUNNER_LOG_STATUS_UNSPECIFIED: {
    icon: CirclePause,
    className: 'text-muted-foreground',
  },
  APP_RUNNER_LOG_STATUS_RUNNING: {
    icon: LoaderCircle,
    className: 'text-primary',
  },
  APP_RUNNER_LOG_STATUS_SUCCEEDED: {
    icon: CircleCheck,
    className: 'text-emerald-700 dark:text-emerald-300',
  },
  APP_RUNNER_LOG_STATUS_FAILED: {
    icon: CircleX,
    className: 'text-destructive',
  },
  APP_RUNNER_LOG_STATUS_PARTIAL_SUCCEEDED: {
    icon: CircleCheck,
    className: 'text-emerald-700 dark:text-emerald-300',
  },
  APP_RUNNER_LOG_STATUS_STOPPED: {
    icon: CirclePause,
    className: 'text-muted-foreground',
  },
  APP_RUNNER_LOG_STATUS_PAUSED: {
    icon: CirclePause,
    className: 'text-muted-foreground',
  },
}

function formatTime(value: string | undefined) {
  return value ? new Date(value).toLocaleString() : '—'
}

function formatDuration(value: number | undefined) {
  return value === undefined ? '—' : `${value.toFixed(3)}s`
}

function formatTokens(value: number | undefined) {
  return value === undefined ? '—' : value.toLocaleString()
}

function NamedReference({ reference, className, href }: {
  reference: NamedRef | undefined,
  className?: string
  href?: string
}) {
  if (!reference?.id)
    return <span className="text-muted-foreground">—</span>

  const content = (
    <span className={cn('inline-block truncate', className)}>
      {reference.displayName || reference.id}
    </span>
  )

  return (
    <ReferenceTooltip id={reference.id}>
      {href
        ? (
          <Link
            href={href}
            className="text-primary hover:underline"
            onClick={event => event.stopPropagation()}
          >
            {content}
          </Link>
        )
        : content}
    </ReferenceTooltip>
  )
}

export function getAppRunnerLogColumns(
  t: TFunction,
  environmentManagementEnabled: boolean,
): ColumnDef<AppRunnerLog>[] {
  return [
    {
      id: 'expander',
      header: () => null,
      size: 40,
      cell: ({ row, table }) => hasAppRunnerLogDetail(row.original)
        ? (
          <ChevronRight
            aria-hidden="true"
            className={cn(
              'size-4 text-muted-foreground transition-transform',
              row.original.id === table.options.meta?.expandedId && 'rotate-90',
            )}
          />
        )
        : null,
    },
    {
      header: t('table.time'),
      accessorKey: 'timestamp',
      size: 190,
      cell: ({ row }) => <span className="whitespace-nowrap">{formatTime(row.original.timestamp)}</span>,
    },
    {
      header: t('table.status'),
      accessorKey: 'status',
      size: 150,
      cell: ({ row }) => {
        const status = row.original.status ?? 'APP_RUNNER_LOG_STATUS_UNSPECIFIED'
        const { icon: Icon, className } = statusPresentation[status]
        return (
          <span className={`inline-flex items-center gap-1.5 text-sm whitespace-nowrap ${className}`}>
            <Icon className="size-3.5" />
            {t(statusLabelKeys[status])}
          </span>
        )
      },
    },
    {
      header: t('table.app'),
      accessorKey: 'app',
      size: 240,
      cell: ({ row }) => (
        <div className="grid gap-0.5">
          <NamedReference reference={row.original.app} className="max-w-[220px]" />
          <span className="max-w-[220px] truncate text-xs text-muted-foreground">
            {row.original.workspace?.displayName || row.original.workspace?.id || '—'}
          </span>
        </div>
      ),
    },
    ...(environmentManagementEnabled ? [{
      header: t('table.environment'),
      accessorKey: 'environment',
      size: 180,
      cell: ({ row }) => {
        const environment = row.original.environment
        // A built-in row has no environment of its own to open, so it names the
        // origin without pretending to be a link. The name is the console's to
        // choose: the server sends no display name it could not translate.
        if (!environment?.id)
          return <span className="text-muted-foreground">{t('filter.builtInEnvironment')}</span>
        return (
          <NamedReference
            reference={environment}
            className="max-w-[180px]"
            href={`/dashboard/environments/${environment.id}`}
          />
        )
      },
    }] satisfies ColumnDef<AppRunnerLog>[] : []),
    {
      header: t('table.version'),
      accessorKey: 'version',
      size: 150,
      cell: ({ row }) => {
        const version = row.original.version
        if (!version)
          return <span className="text-muted-foreground">—</span>
        return (
          <ReferenceTooltip id={version.id}>
            <span className="inline-block max-w-[150px] truncate font-medium">
              {workflowVersionName(version, t)}
            </span>
          </ReferenceTooltip>
        )
      },
    },
    {
      header: t('table.duration'),
      accessorKey: 'durationSeconds',
      size: 120,
      cell: ({ row }) => <span className="whitespace-nowrap">{formatDuration(row.original.durationSeconds)}</span>,
    },
    {
      header: t('table.tokens'),
      accessorKey: 'totalTokens',
      size: 120,
      cell: ({ row }) => <span className="whitespace-nowrap">{formatTokens(row.original.totalTokens)}</span>,
    },
    {
      header: t('table.operator'),
      accessorKey: 'operator',
      size: 240,
      cell: ({ row }) => <NamedReference reference={row.original.operator} className="max-w-[220px]" />,
    },
    {
      header: t('table.source'),
      accessorKey: 'source',
      size: 140,
      cell: ({ row }) => (
        <span className="inline-flex items-center rounded-full bg-muted px-2 py-px text-xs leading-4 whitespace-nowrap text-muted-foreground">
          {t(appRunnerLogSourceLabelKeys[row.original.source ?? 'APP_RUNNER_LOG_SOURCE_UNSPECIFIED'])}
        </span>
      ),
    },
  ]
}
