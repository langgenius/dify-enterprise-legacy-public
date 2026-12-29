'use client'

import { cn } from '@/lib/utils'
import type { Environment, EnvironmentActivity } from '@/services/environments'
import { dividesCpuPool } from '@/services/environments'
import { formatMillicores, requireMillicores } from './cpu'

export const NO_VALUE = '—'

// A metric an environment cannot answer for reads as missing rather than as
// zero, so the value is dimmed instead of being formatted as a figure. A metric
// that reports trouble says so in its own colour, which missing still overrides.
export function EnvironmentMetric({ value, label, alarming, compact }: {
  value: string | undefined
  label: string
  alarming?: boolean
  compact?: boolean
}) {
  const missing = !value
  return (
    <span className="inline-flex items-baseline gap-1.5 whitespace-nowrap">
      <strong className={cn(
        compact ? 'text-xl' : 'text-2xl',
        'font-semibold tabular-nums',
        missing ? 'text-muted-foreground' : alarming && 'text-destructive',
      )}
      >
        {missing ? NO_VALUE : value}
      </strong>
      <span className={cn('text-sm', missing || !alarming ? 'text-muted-foreground' : 'text-destructive')}>{label}</span>
    </span>
  )
}

export function activityByEnvironment(items: EnvironmentActivity[] | undefined): Map<string, EnvironmentActivity> {
  const byEnvironment = new Map<string, EnvironmentActivity>()
  items?.forEach((item) => {
    if (item.environmentId)
      byEnvironment.set(item.environmentId, item)
  })
  return byEnvironment
}

// Absence is reported as undefined rather than as the placeholder string, so a
// caller has one way to ask "is this known" instead of two.
export function formatCount(value: number | undefined): string | undefined {
  return value === undefined ? undefined : value.toLocaleString()
}

// The server reports failures and invocations rather than a rate so that an
// environment nothing called reads as unknown instead of as healthy. Returning
// undefined for an empty window keeps that distinction on screen.
export function formatErrorRate(activity: EnvironmentActivity | undefined): string | undefined {
  const invocations = activity?.invocationCount
  if (!invocations)
    return undefined

  const percent = ((activity.failedInvocationCount ?? 0) / invocations) * 100
  if (percent === 0)
    return '0%'
  // Rounding a handful of failures out of a busy window down to 0% would hide
  // the very thing the rate is read for.
  if (percent < 0.1)
    return '<0.1%'
  return percent < 10 ? `${percent.toFixed(1)}%` : `${Math.round(percent)}%`
}

// Only a divided pool holds a share per app; a shared environment's one runner
// holds the whole allocation, so held and total are the same figure.
export function formatCpuAllocation(environment: Environment): string {
  const pool = requireMillicores(environment.cpuPoolMillicores, 'environment.cpuPoolMillicores', 100)
  if (!dividesCpuPool(environment))
    return formatMillicores(pool)
  const held = requireMillicores(environment.usage?.occupiedCpuMillicores, 'environment.usage.occupiedCpuMillicores')
  return `${formatMillicores(held)} / ${formatMillicores(pool)}`
}
