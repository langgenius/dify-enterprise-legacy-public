'use client'

import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleCheck, CirclePause, CircleX, Info } from 'lucide-react'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'
import type {
  EnvironmentMode,
  VisibleEnvironmentStatus,
} from '@/services/environments'

export function ModeBadge({ mode }: { mode: EnvironmentMode | undefined }) {
  return (
    <span className="inline-flex items-center rounded-full bg-muted px-2 py-px text-xs leading-4 whitespace-nowrap text-muted-foreground">
      <ModeLabel mode={mode} />
    </span>
  )
}

export function ModeLabel({ mode }: { mode: EnvironmentMode | undefined }) {
  const { t } = useTranslation('environment')
  const value = mode ?? 'ENVIRONMENT_MODE_UNSPECIFIED'
  const descriptionKey = value === 'ENVIRONMENT_MODE_SHARED' || value === 'ENVIRONMENT_MODE_ISOLATED'
    ? `modeDescription.${value}`
    : undefined

  const label = (
    <span
      className={cn(descriptionKey && 'cursor-help underline decoration-dotted underline-offset-4')}
      tabIndex={descriptionKey ? 0 : undefined}
    >
      {t(`mode.${value}`)}
    </span>
  )

  if (!descriptionKey)
    return label

  return (
    <Tooltip>
      <TooltipTrigger asChild>{label}</TooltipTrigger>
      <TooltipContent className="max-w-xs text-wrap">{t(descriptionKey)}</TooltipContent>
    </Tooltip>
  )
}

const statusPresentation: Record<VisibleEnvironmentStatus, {
  icon: ReactNode
  className: string
}> = {
  ENVIRONMENT_STATUS_UNSPECIFIED: {
    icon: <CirclePause aria-hidden className="size-3.5" />,
    className: 'text-muted-foreground',
  },
  ENVIRONMENT_STATUS_PENDING: {
    icon: <span aria-hidden className="block size-3.5 shrink-0 rounded-full border-[1.5px] border-current border-r-transparent motion-safe:animate-spin" />,
    className: 'text-primary',
  },
  ENVIRONMENT_STATUS_READY: {
    icon: <CircleCheck aria-hidden className="size-3.5" />,
    className: 'text-emerald-700 dark:text-emerald-300',
  },
  ENVIRONMENT_STATUS_FAILED: {
    icon: <CircleX aria-hidden className="size-3.5" />,
    className: 'text-destructive',
  },
}

export function StatusBadge({ status, failure }: {
  status: VisibleEnvironmentStatus | undefined
  failure?: string
}) {
  const { t } = useTranslation('environment')
  const value = status ?? 'ENVIRONMENT_STATUS_UNSPECIFIED'
  const { icon, className } = statusPresentation[value]
  const content = (
    <span
      className={cn('inline-flex items-center gap-1.5 text-sm whitespace-nowrap', className)}
      tabIndex={failure ? 0 : undefined}
    >
      {icon}
      {t(`status.${value}`)}
      {failure ? <Info aria-hidden className="size-3.5" /> : null}
    </span>
  )
  if (!failure)
    return content
  return (
    <Tooltip>
      <TooltipTrigger asChild>{content}</TooltipTrigger>
      <TooltipContent side="bottom" align="start" className="max-w-sm break-words whitespace-pre-wrap">
        {failure}
      </TooltipContent>
    </Tooltip>
  )
}
