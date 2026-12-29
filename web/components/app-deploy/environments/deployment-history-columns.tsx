'use client'

import type { ColumnDef } from '@tanstack/react-table'
import type { TFunction } from 'i18next'
import { ChevronRight, CircleCheck, CircleX, LoaderCircle } from 'lucide-react'
import CopyToClipboard from '@/components/copy-to-clipboard'
import { cn } from '@/lib/utils'
import type { DeploymentOperation, DeploymentOperationOutcome } from '@/server/api/appdeploy/v1'
import { Reference, ReferenceTooltip } from '../reference'
import {
  formatDuration,
  formatTimestamp,
  operationFailureCode,
  operationFailureMessage,
  operationOutcomeKeys,
  referenceName,
} from './deployment-detail-utils'
import { WorkflowVersionCell } from './workflow-version'

const outcomePresentation: Record<DeploymentOperationOutcome, {
  icon: typeof CircleCheck
  className: string
}> = {
  DEPLOYMENT_OPERATION_OUTCOME_UNSPECIFIED: {
    icon: LoaderCircle,
    className: 'text-primary',
  },
  DEPLOYMENT_OPERATION_OUTCOME_IN_PROGRESS: {
    icon: LoaderCircle,
    className: 'text-primary',
  },
  DEPLOYMENT_OPERATION_OUTCOME_SUCCEEDED: {
    icon: CircleCheck,
    className: 'text-emerald-700 dark:text-emerald-300',
  },
  DEPLOYMENT_OPERATION_OUTCOME_FAILED: {
    icon: CircleX,
    className: 'text-destructive',
  },
}

export function getDeploymentHistoryColumns(t: TFunction): ColumnDef<DeploymentOperation>[] {
  return [
    {
      id: 'expander',
      size: 44,
      cell: ({ row, table }) => operationFailureMessage(row.original)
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
      header: t('history.time'),
      accessorKey: 'requestedAt',
      size: 175,
      cell: ({ row }) => <span className="whitespace-nowrap">{formatTimestamp(row.original.requestedAt)}</span>,
    },
    {
      header: t('history.outcome'),
      accessorKey: 'outcome',
      size: 140,
      cell: ({ row }) => {
        const outcome = row.original.outcome ?? 'DEPLOYMENT_OPERATION_OUTCOME_UNSPECIFIED'
        const { icon: Icon, className } = outcomePresentation[outcome]
        return (
          <span className={`inline-flex items-center gap-1.5 text-sm whitespace-nowrap ${className}`}>
            <Icon className="size-3.5" />
            {t(operationOutcomeKeys[outcome])}
          </span>
        )
      },
    },
    {
      header: t('history.type'),
      accessorKey: 'type',
      size: 120,
      cell: ({ row }) => row.original.type === 'DEPLOYMENT_OPERATION_TYPE_UNDEPLOY'
        ? t('history.type.undeploy')
        : t('history.type.deploy'),
    },
    {
      header: t('history.app'),
      accessorKey: 'app',
      size: 220,
      cell: ({ row }) => (
        <div className="grid gap-1">
          <Reference name={referenceName(row.original.app)} id={row.original.app?.id} unavailableLabel={t('history.nameUnavailable')} />
          <ReferenceTooltip id={row.original.workspace?.id}>
            <span className="text-xs text-muted-foreground">
              {referenceName(row.original.workspace) || row.original.workspace?.id}
            </span>
          </ReferenceTooltip>
        </div>
      ),
    },
    {
      header: t('history.version'),
      accessorKey: 'version',
      size: 180,
      cell: ({ row }) => <WorkflowVersionCell version={row.original.version} t={t} />,
    },
    {
      header: t('history.operator'),
      accessorKey: 'operator',
      size: 170,
      cell: ({ row }) => <Reference name={row.original.operator?.display_name} id={row.original.operator?.id} unavailableLabel={t('history.nameUnavailable')} />,
    },
    {
      header: t('history.duration'),
      accessorKey: 'durationMilliseconds',
      size: 120,
      cell: ({ row }) => {
        const inProgress = row.original.outcome === 'DEPLOYMENT_OPERATION_OUTCOME_IN_PROGRESS'
        return <span className="whitespace-nowrap">{formatDuration(row.original.durationMilliseconds, row.original.requestedAt, row.original.finalizedAt)}{inProgress ? <span className="ml-1 text-xs text-muted-foreground">{t('history.soFar')}</span> : null}</span>
      },
    },
  ]
}

// A failed deployment explains itself in a message too long for a cell, so the
// row unfolds it instead of hiding it behind a hover.
export function DeploymentFailureDetail({ operation, t }: {
  operation: DeploymentOperation
  t: TFunction
}) {
  const code = operationFailureCode(operation.failureCode)
  const message = operationFailureMessage(operation)

  return (
    <div className="flex flex-col gap-2 pl-8">
      <div className="flex items-center gap-2 text-sm">
        <span className="text-muted-foreground">{t('history.failureReason')}</span>
        <span className="font-mono text-xs">{code ?? t('history.failureCodeUnavailable')}</span>
        {message ? <CopyToClipboard value={message} size={14} /> : null}
      </div>
      <div className="overflow-x-auto rounded-md border bg-muted/50 p-3 font-mono text-xs leading-relaxed break-all whitespace-pre-wrap select-text">
        {message}
      </div>
    </div>
  )
}
