'use client'

import { useTranslation } from 'react-i18next'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'
import type { AppDeploymentStatus, DashboardAppEnvironment } from '@/services/apps'

type KnownStatus = Exclude<AppDeploymentStatus, 'APP_DEPLOYMENT_STATUS_UNSPECIFIED'>

const statusOrder: KnownStatus[] = [
  'APP_DEPLOYMENT_STATUS_RUNNING',
  'APP_DEPLOYMENT_STATUS_DEPLOYING',
  'APP_DEPLOYMENT_STATUS_UNDEPLOYING',
  'APP_DEPLOYMENT_STATUS_FAILED',
  'APP_DEPLOYMENT_STATUS_ABNORMAL',
]

export const statusClassNames: Record<KnownStatus, {
  text: string,
  dot: string
}> = {
  APP_DEPLOYMENT_STATUS_RUNNING: {
    text: 'text-emerald-700 dark:text-emerald-300',
    dot: 'bg-emerald-500',
  },
  APP_DEPLOYMENT_STATUS_DEPLOYING: {
    text: 'text-primary',
    dot: 'bg-primary motion-safe:animate-pulse',
  },
  APP_DEPLOYMENT_STATUS_UNDEPLOYING: {
    text: 'text-primary',
    dot: 'bg-primary motion-safe:animate-pulse',
  },
  APP_DEPLOYMENT_STATUS_FAILED: {
    text: 'text-destructive',
    dot: 'bg-destructive',
  },
  APP_DEPLOYMENT_STATUS_ABNORMAL: {
    text: 'text-amber-700 dark:text-amber-300',
    dot: 'bg-amber-500',
  },
}

type EnvironmentSummary
  = | { kind: 'notDeployed' }
  | {
    kind: 'builtInOnly',
    status: KnownStatus
  }
  | {
    kind: 'counts',
    counts: {
      status: KnownStatus,
      count: number
    }[]
  }

function knownStatus(status: AppDeploymentStatus | undefined): KnownStatus {
  return status && status !== 'APP_DEPLOYMENT_STATUS_UNSPECIFIED'
    ? status
    : 'APP_DEPLOYMENT_STATUS_ABNORMAL'
}

function summarizeEnvironments(environments: DashboardAppEnvironment[]): EnvironmentSummary {
  if (environments.length === 0)
    return { kind: 'notDeployed' }
  if (environments.length === 1 && environments[0].builtIn) {
    return {
      kind: 'builtInOnly',
      status: knownStatus(environments[0].status),
    }
  }

  const counts = new Map<KnownStatus, number>()
  for (const environment of environments) {
    const status = knownStatus(environment.status)
    counts.set(status, (counts.get(status) ?? 0) + 1)
  }
  return {
    kind: 'counts',
    counts: statusOrder.flatMap(status => counts.has(status) ? [{
      status,
      count: counts.get(status)!,
    }] : []),
  }
}

function StatusDot({ status }: { status: KnownStatus }) {
  return <span aria-hidden className={cn('size-1.5 shrink-0 rounded-full', statusClassNames[status].dot)} />
}

export function DeploymentStatusLabel({ status }: { status: AppDeploymentStatus | undefined }) {
  const { t } = useTranslation('apps')
  const known = knownStatus(status)
  return (
    <span className={cn('inline-flex items-center gap-1.5 text-sm whitespace-nowrap', statusClassNames[known].text)}>
      <StatusDot status={known} />
      {t(`status.${known}`)}
    </span>
  )
}

export function EnvironmentSummaryCell({ environments, environmentsEnabled }: {
  environments: DashboardAppEnvironment[]
  environmentsEnabled: boolean
}) {
  const { t } = useTranslation('apps')
  const summary = summarizeEnvironments(environments)

  if (summary.kind === 'notDeployed')
    return <span className="text-muted-foreground">{t('environments.notDeployed')}</span>
  if (summary.kind === 'builtInOnly' && !environmentsEnabled)
    return <DeploymentStatusLabel status={summary.status} />

  const label = summary.kind === 'builtInOnly'
    ? (
      <span className={cn('inline-flex items-center gap-1.5', statusClassNames[summary.status].text)}>
        <StatusDot status={summary.status} />
        {t('environments.builtIn')} · {t(`status.${summary.status}`)}
      </span>
    )
    : (
      <span className="inline-flex flex-wrap items-center gap-x-3 gap-y-1">
        {summary.counts.map(({ status, count }) => (
          <span key={status} className={cn('inline-flex items-center gap-1.5', statusClassNames[status].text)}>
            <StatusDot status={status} />
            <span className="tabular-nums">{count}</span>
            {t(`status.${status}`)}
          </span>
        ))}
      </span>
    )

  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span className="inline-flex cursor-default text-sm whitespace-nowrap" tabIndex={0}>{label}</span>
      </TooltipTrigger>
      <TooltipContent side="bottom" align="start" className="p-0">
        <div className="px-3 pt-2 pb-1 text-muted-foreground">{t('environments.detail')}</div>
        <ul className="max-h-72 min-w-48 overflow-y-auto px-3 pb-2">
          {environments.map((environment) => {
            const status = knownStatus(environment.status)
            return (
              <li
                key={environment.builtIn ? 'built-in' : environment.environment?.id}
                className="flex items-center justify-between gap-6 py-1"
              >
                <span className="flex min-w-0 items-center gap-1.5">
                  <StatusDot status={status} />
                  <span className="truncate">
                    {environment.builtIn
                      ? t('environments.builtIn')
                      : environment.environment?.displayName || environment.environment?.id}
                  </span>
                </span>
                <span className={cn('shrink-0', statusClassNames[status].text)}>{t(`status.${status}`)}</span>
              </li>
            )
          })}
        </ul>
      </TooltipContent>
    </Tooltip>
  )
}
