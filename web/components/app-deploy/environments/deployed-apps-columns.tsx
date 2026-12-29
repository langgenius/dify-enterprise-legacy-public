'use client'

import type { ColumnDef } from '@tanstack/react-table'
import type { TFunction } from 'i18next'
import { ArrowDown, ArrowDownToLine, ArrowUp, ArrowUpDown, CircleCheck, CirclePause, History, LoaderCircle, MoreHorizontal, SlidersHorizontal } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import type {
  EnvironmentDeployedApp,
  EnvironmentDeployedAppSortBy,
  EnvironmentDeployedAppSortOrder,
} from '@/server/api/appdeploy/v1'
import { Reference, ReferenceTooltip } from '../reference'
import {
  type VisibleRuntimeState,
  formatTimestamp,
  referenceName,
  runtimeStateKeys,
} from './deployment-detail-utils'
import { NO_VALUE, formatCount } from './environment-metrics'
import { formatMillicores, requireMillicores } from './cpu'
import { WorkflowVersionCell } from './workflow-version'

type DeployedAppActions = {
  onHistory: (app: EnvironmentDeployedApp) => void
  onEditResources: (app: EnvironmentDeployedApp) => void
  onUndeploy: (app: EnvironmentDeployedApp) => void
}

export type DeployedAppColumnsOptions = {
  divided: boolean
  sortBy: EnvironmentDeployedAppSortBy
  sortOrder: EnvironmentDeployedAppSortOrder
  onSort: (sortBy: EnvironmentDeployedAppSortBy) => void
  actions: DeployedAppActions
}

const runtimeStatePresentation: Record<VisibleRuntimeState, {
  icon: typeof CircleCheck
  className: string
}> = {
  RUNTIME_STATE_RUNNING: {
    icon: CircleCheck,
    className: 'text-emerald-700 dark:text-emerald-300',
  },
  RUNTIME_STATE_STARTING: {
    icon: LoaderCircle,
    className: 'text-primary',
  },
  RUNTIME_STATE_STOPPING: {
    icon: CirclePause,
    className: 'text-muted-foreground',
  },
  RUNTIME_STATE_ERROR: {
    icon: CirclePause,
    className: 'text-muted-foreground',
  },
  RUNTIME_STATE_UNKNOWN: {
    icon: CirclePause,
    className: 'text-muted-foreground',
  },
}

export function getDeployedAppColumns(
  t: TFunction,
  { divided, sortBy, sortOrder, onSort, actions }: DeployedAppColumnsOptions,
): ColumnDef<EnvironmentDeployedApp>[] {
  return [
    {
      header: t('apps.app'),
      accessorKey: 'app',
      size: 240,
      cell: ({ row }) => (
        <div className="grid gap-1">
          <Reference name={referenceName(row.original.app)} id={row.original.app?.id} unavailableLabel={t('history.nameUnavailable')} />
          <ReferenceTooltip id={row.original.workspace?.id}>
            <span className="truncate text-xs text-muted-foreground">
              {referenceName(row.original.workspace) || row.original.workspace?.id}
            </span>
          </ReferenceTooltip>
        </div>
      ),
    },
    {
      header: t('apps.currentVersion'),
      accessorKey: 'currentVersion',
      size: 190,
      cell: ({ row }) => (
        <div className="flex items-center gap-2">
          <WorkflowVersionCell version={row.original.currentVersion} t={t} />
          <VersionFreshness versionsBehind={row.original.versionsBehind} t={t} />
        </div>
      ),
    },
    {
      header: t('apps.state'),
      accessorKey: 'runtimeState',
      size: 180,
      cell: ({ row }) => {
        const runtimeState = row.original.runtimeState
        if (!runtimeState || runtimeState === 'RUNTIME_STATE_UNSPECIFIED' || runtimeState === 'RUNTIME_STATE_UNDEPLOYED')
          throw new Error('EnvironmentDeployedApp returned an invalid runtime state')
        const { icon: Icon, className } = runtimeStatePresentation[runtimeState]
        return (
          <span className={`inline-flex items-center gap-1.5 text-sm whitespace-nowrap ${className}`}>
            <Icon className="size-3.5" />
            {t(runtimeStateKeys[runtimeState])}
          </span>
        )
      },
    },
    {
      header: () => (
        <SortableHeader
          label={t('apps.recentInvocations')}
          value="ENVIRONMENT_DEPLOYED_APP_SORT_BY_RECENT_INVOCATION_COUNT"
          sortBy={sortBy}
          sortOrder={sortOrder}
          onSort={onSort}
        />
      ),
      accessorKey: 'recentInvocationCount',
      size: 150,
      cell: ({ row }) => {
        const count = formatCount(row.original.recentInvocationCount)
        return count === undefined
          ? <span className="text-muted-foreground">{NO_VALUE}</span>
          : <span className="tabular-nums">{count}</span>
      },
    },
    // Shared environments size one runner rather than each app.
    ...divided
      ? [{
        header: () => (
          <SortableHeader
            label={t('apps.cpu')}
            value="ENVIRONMENT_DEPLOYED_APP_SORT_BY_CPU"
            sortBy={sortBy}
            sortOrder={sortOrder}
            onSort={onSort}
          />
        ),
        id: 'cpu',
        size: 160,
        cell: ({ row }) => <AppCpuCell app={row.original} />,
      } satisfies ColumnDef<EnvironmentDeployedApp>]
      : [],
    {
      header: t('apps.deployedAt'),
      accessorKey: 'deployedAt',
      size: 170,
      cell: ({ row }) => <span className="whitespace-nowrap">{formatTimestamp(row.original.deployedAt)}</span>,
    },
    {
      header: t('apps.deployedBy'),
      accessorKey: 'deployedBy',
      size: 170,
      cell: ({ row }) => <Reference name={row.original.deployedBy?.display_name} id={row.original.deployedBy?.id} unavailableLabel={t('history.nameUnavailable')} />,
    },
    {
      id: 'actions',
      size: 56,
      cell: ({ row }) => <AppActionsCell app={row.original} divided={divided} t={t} actions={actions} />,
    },
  ]
}

function SortableHeader({ label, value, sortBy, sortOrder, onSort }: {
  label: string
  value: EnvironmentDeployedAppSortBy
  sortBy: EnvironmentDeployedAppSortBy
  sortOrder: EnvironmentDeployedAppSortOrder
  onSort: (sortBy: EnvironmentDeployedAppSortBy) => void
}) {
  const active = sortBy === value
  let Icon = ArrowUpDown
  if (active)
    Icon = sortOrder === 'ENVIRONMENT_DEPLOYED_APP_SORT_ORDER_DESCENDING' ? ArrowDown : ArrowUp
  return (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      className={active ? '-ml-3 text-primary' : '-ml-3 text-muted-foreground'}
      onClick={() => onSort(value)}
    >
      {label}
      <Icon className="ml-1 size-3.5" />
    </Button>
  )
}

// versions_behind is absent when the source app's published versions could not
// be read, which is not the same answer as being up to date.
function VersionFreshness({ versionsBehind, t }: {
  versionsBehind: number | undefined
  t: TFunction
}) {
  if (versionsBehind === undefined)
    return null

  if (versionsBehind === 0)
    return <span className="text-xs whitespace-nowrap text-muted-foreground">{t('apps.latestVersion')}</span>

  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span className="inline-flex cursor-help items-center gap-0.5 text-xs text-muted-foreground tabular-nums">
          <ArrowUp className="size-3" />
          {versionsBehind}
        </span>
      </TooltipTrigger>
      <TooltipContent>{t('apps.versionsBehind', { count: versionsBehind })}</TooltipContent>
    </Tooltip>
  )
}

function AppCpuCell({ app }: {
  app: EnvironmentDeployedApp
}) {
  const share = requireMillicores(app.sizing?.isolatedCpuMillicores, 'app.sizing.isolatedCpuMillicores', 100)
  return <span className="font-medium whitespace-nowrap tabular-nums">{formatMillicores(share)} vCPU</span>
}

function AppActionsCell({ app, divided, t, actions }: {
  app: EnvironmentDeployedApp
  divided: boolean
  t: TFunction
  actions: DeployedAppActions
}) {
  const undeployable = Boolean(app.deploymentId)

  return (
    <div
      className="flex justify-end"
      onClick={event => event.stopPropagation()}
      onKeyDown={event => event.stopPropagation()}
    >
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon">
            <span className="sr-only">{t('actions.open')}</span>
            <MoreHorizontal className="size-4" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onClick={() => actions.onHistory(app)}>
            <History className="mr-2 size-4" />
            {t('apps.history')}
          </DropdownMenuItem>
          {divided
            ? (
              <DropdownMenuItem onClick={() => actions.onEditResources(app)}>
                <SlidersHorizontal className="mr-2 size-4" />
                {t('apps.editResources')}
              </DropdownMenuItem>
            )
            : null}
          <DropdownMenuItem
            variant="destructive"
            disabled={!undeployable}
            onClick={() => actions.onUndeploy(app)}
          >
            <ArrowDownToLine className="mr-2 size-4" />
            {t('apps.undeploy')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  )
}
