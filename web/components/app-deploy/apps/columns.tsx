'use client'

import type { ColumnDef } from '@tanstack/react-table'
import type { TFunction } from 'i18next'
import Link from 'next/link'
import { ArrowDown, ArrowUp, ArrowUpDown } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { Reference, ReferenceTooltip } from '../reference'
import { AppIcon } from './app-icon'
import { EnvironmentSummaryCell } from './environment-summary'
import type {
  DashboardApp,
  DashboardAppSortBy,
  DashboardAppSortOrder,
} from '@/services/apps'

export type AppSort = {
  sortBy: DashboardAppSortBy;
  sortOrder: DashboardAppSortOrder;
}

function NameCell({ app, t }: {
  app: DashboardApp;
  t: TFunction
}) {
  return (
    <div className="flex min-w-0 items-center gap-3">
      <AppIcon app={app} />
      <div className="min-w-0 flex-1">
        <ReferenceTooltip id={app.appId} name={app.name}>
          <Link
            href={`/dashboard/apps/${app.appId}`}
            prefetch={false}
            className="block truncate font-medium hover:underline"
            onClick={event => event.stopPropagation()}
          >
            {app.name}
          </Link>
        </ReferenceTooltip>
        <div className="truncate text-xs text-muted-foreground">
          {t(`type.${app.type ?? 'APP_TYPE_UNSPECIFIED'}`)}
        </div>
      </div>
    </div>
  )
}

function CreatorCell({ app, t }: {
  app: DashboardApp;
  t: TFunction
}) {
  if (!app.creator) {
    return (
      <span className="block truncate text-muted-foreground italic">
        {t('creator.unavailable')}
      </span>
    )
  }
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <div tabIndex={0} className="min-w-0">
          <div className="truncate">
            {app.creator.name || app.creator.email}
          </div>
          {app.creator.name && app.creator.email ? (
            <div className="truncate text-xs text-muted-foreground">
              {app.creator.email}
            </div>
          ) : null}
        </div>
      </TooltipTrigger>
      <TooltipContent className="max-w-[440px] break-all whitespace-normal">
        <div>{app.creator.name || app.creator.email}</div>
        {app.creator.name && app.creator.email ? (
          <div className="text-xs text-muted-foreground">
            {app.creator.email}
          </div>
        ) : null}
      </TooltipContent>
    </Tooltip>
  )
}

function SortableHeader({
  label,
  value,
  sort,
  onSort,
}: {
  label: string;
  value: DashboardAppSortBy;
  sort: AppSort;
  onSort: (sortBy: DashboardAppSortBy) => void;
}) {
  const active = sort.sortBy === value
  let Icon = ArrowUpDown
  if (active) {
    Icon
      = sort.sortOrder === 'DASHBOARD_APP_SORT_ORDER_DESCENDING'
        ? ArrowDown
        : ArrowUp
  }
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

function InvocationsCell({
  app,
  t,
  unavailable,
  environmentsEnabled,
}: {
  app: DashboardApp;
  t: TFunction;
  unavailable: boolean;
  environmentsEnabled: boolean;
}) {
  if (unavailable) {
    return (
      <Tooltip>
        <TooltipTrigger asChild>
          <span tabIndex={0} className="cursor-help text-muted-foreground">
            —
          </span>
        </TooltipTrigger>
        <TooltipContent>{t('invocations.unavailable')}</TooltipContent>
      </Tooltip>
    )
  }
  if (!app.invocations) return <span className="text-muted-foreground">—</span>

  const total = (
    <span className="tabular-nums">
      {(app.invocations.total ?? 0).toLocaleString()}
    </span>
  )
  if (!environmentsEnabled) return total
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span tabIndex={0} className="cursor-default">
          {total}
        </span>
      </TooltipTrigger>
      <TooltipContent side="bottom" align="start" className="p-0">
        <div className="px-3 pt-2 pb-1 text-muted-foreground">
          {t('invocations.detail')}
        </div>
        <ul className="max-h-72 min-w-48 overflow-y-auto px-3 pb-2">
          {(app.invocations.environments ?? []).map(environment => (
            <li
              key={
                environment.builtIn ? 'built-in' : environment.environment?.id
              }
              className="flex items-center justify-between gap-6 py-1"
            >
              <span className="truncate">
                {environment.builtIn
                  ? t('environments.builtIn')
                  : environment.environment?.displayName
                    || environment.environment?.id}
              </span>
              <span className="shrink-0 tabular-nums">
                {(environment.count ?? 0).toLocaleString()}
              </span>
            </li>
          ))}
        </ul>
      </TooltipContent>
    </Tooltip>
  )
}

export function getAppColumns(
  t: TFunction,
  sort: AppSort,
  onSort: (sortBy: DashboardAppSortBy) => void,
  environmentsEnabled: boolean,
  invocationsUnavailable: boolean,
): ColumnDef<DashboardApp>[] {
  return [
    {
      id: 'name',
      header: () => (
        <SortableHeader
          label={t('columns.name')}
          value="DASHBOARD_APP_SORT_BY_NAME"
          sort={sort}
          onSort={onSort}
        />
      ),
      size: 280,
      cell: ({ row }) => <NameCell app={row.original} t={t} />,
    },
    {
      id: 'workspace',
      header: t('columns.workspace'),
      size: 200,
      cell: ({ row }) => (
        <Reference
          truncate
          name={row.original.workspace?.displayName}
          id={row.original.workspace?.id}
          unavailableLabel={t('workspace.unavailable')}
        />
      ),
    },
    {
      id: 'environments',
      header: environmentsEnabled
        ? t('columns.environments')
        : t('columns.deploymentStatus'),
      size: 240,
      cell: ({ row }) => (
        <EnvironmentSummaryCell
          environments={row.original.environments ?? []}
          environmentsEnabled={environmentsEnabled}
        />
      ),
    },
    {
      id: 'invocations',
      header: () => (
        <SortableHeader
          label={t('columns.invocations')}
          value="DASHBOARD_APP_SORT_BY_INVOCATIONS"
          sort={sort}
          onSort={onSort}
        />
      ),
      size: 140,
      cell: ({ row }) => (
        <InvocationsCell
          app={row.original}
          t={t}
          unavailable={invocationsUnavailable}
          environmentsEnabled={environmentsEnabled}
        />
      ),
    },
    {
      id: 'creator',
      header: t('columns.creator'),
      size: 200,
      cell: ({ row }) => <CreatorCell app={row.original} t={t} />,
    },
  ]
}
