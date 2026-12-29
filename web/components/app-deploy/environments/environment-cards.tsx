'use client'

import { TriangleAlert } from 'lucide-react'
import Link from 'next/link'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import type { Environment, EnvironmentActivity } from '@/services/environments'
import { environmentFailure, environmentStatusFilter } from '@/services/environments'
import {
  EnvironmentMetric,
  formatCount,
  formatCpuAllocation,
  formatErrorRate,
} from './environment-metrics'
import { ModeLabel, StatusBadge } from './badges'
import { failedDeploymentHistoryHref } from './deployment-detail-utils'
import { EnvironmentActionsMenu } from './environment-actions'

type EnvironmentCardsProps = {
  environments: Environment[]
  activity: Map<string, EnvironmentActivity>
  emptyDescription: string
}

export function EnvironmentCards({ environments, activity, emptyDescription }: EnvironmentCardsProps) {
  if (environments.length === 0) {
    return (
      <div className="flex h-24 items-center justify-center rounded-md border text-sm text-muted-foreground">
        {emptyDescription}
      </div>
    )
  }

  return (
    <div className="grid grid-cols-[repeat(auto-fill,minmax(20rem,1fr))] gap-4">
      {environments.map(environment => (
        <EnvironmentCard
          key={environment.id}
          environment={environment}
          activity={activity.get(environment.id ?? '')}
        />
      ))}
    </div>
  )
}

function EnvironmentCard({ environment, activity }: {
  environment: Environment
  activity: EnvironmentActivity | undefined
}) {
  const { t } = useTranslation('environment')
  const appCount = activity?.deployedAppCount
  const failedDeployments = activity?.failedDeploymentCount ?? 0

  return (
    <div className={cn(
      'flex flex-col gap-4 rounded-xl border bg-card p-5 shadow-sm',
      failedDeployments > 0 && 'border-destructive/30',
    )}>
      <div className="flex items-start justify-between gap-3">
        <div className="flex min-w-0 flex-col gap-1">
          <Link
            href={`/dashboard/environments/${environment.id}`}
            className="truncate font-semibold hover:underline"
          >
            {environment.displayName}
          </Link>
          {environment.description
            ? <span className="truncate text-sm text-muted-foreground">{environment.description}</span>
            : null}
        </div>
        <div className="flex flex-none items-center gap-1">
          <StatusBadge
            status={environmentStatusFilter(environment.status)}
            failure={environmentFailure(environment)}
          />
          <EnvironmentActionsMenu environment={environment} />
        </div>
      </div>

      {appCount === 0
        ? <span className="py-1 text-lg font-medium text-muted-foreground">{t('list.noApps')}</span>
        : (
          <div className="flex flex-wrap items-baseline gap-x-6 gap-y-2">
            <EnvironmentMetric compact value={formatCount(appCount)} label={t('list.appsUnit')} />
            <EnvironmentMetric compact value={formatCount(activity?.invocationCount)} label={t('list.invocationsUnit')} />
            <EnvironmentMetric compact value={formatErrorRate(activity)} label={t('list.errorRateUnit')} />
          </div>
        )}

      {failedDeployments > 0
        ? (
          <Link
            href={failedDeploymentHistoryHref(environment.id)}
            className="inline-flex items-center gap-1.5 text-sm text-destructive hover:underline"
          >
            <TriangleAlert className="size-3.5" />
            {t('list.failedDeployments', { count: failedDeployments })}
          </Link>
        )
        : null}

      <div className="mt-auto border-t pt-3 text-sm text-muted-foreground">
        <ModeLabel mode={environment.mode} />
        {' · '}
        {t('list.cpuFooter', { cpu: formatCpuAllocation(environment) })}
      </div>
    </div>
  )
}
