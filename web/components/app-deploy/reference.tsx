'use client'

import type { ReactElement } from 'react'
import CopyToClipboard from '@/components/copy-to-clipboard'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'

export function ReferenceTooltip({
  id,
  name,
  children,
}: {
  id: string | undefined;
  name?: string;
  children: ReactElement;
}) {
  if (!id && !name) return children

  return (
    <Tooltip>
      <TooltipTrigger asChild>{children}</TooltipTrigger>
      <TooltipContent aria-label={[name, id].filter(Boolean).join(' ')} className="max-w-[440px] space-y-1 break-all whitespace-normal">
        {name ? <div className="font-medium">{name}</div> : null}
        {id ? (
          <div className="flex items-center gap-2">
            <span className="font-mono text-xs text-muted-foreground">
              {id}
            </span>
            <CopyToClipboard value={id} onClick={event => event.stopPropagation()} />
          </div>
        ) : null}
      </TooltipContent>
    </Tooltip>
  )
}

export function Reference({
  name,
  id,
  unavailableLabel,
  truncate,
}: {
  name: string | undefined;
  id: string | undefined;
  unavailableLabel: string;
  truncate?: boolean;
}) {
  if (!name) {
    return (
      <ReferenceTooltip id={truncate ? id : undefined}>
        <div tabIndex={truncate && id ? 0 : undefined} className="grid gap-1">
          <span
            className={cn(
              'text-muted-foreground italic',
              truncate && 'truncate',
            )}
          >
            {unavailableLabel}
          </span>
          <span
            className={cn(
              'font-mono text-xs text-muted-foreground',
              truncate && 'truncate',
            )}
          >
            {id}
          </span>
        </div>
      </ReferenceTooltip>
    )
  }

  return (
    <ReferenceTooltip id={id} name={truncate ? name : undefined}>
      <span
        tabIndex={truncate ? 0 : undefined}
        className={cn('font-medium', truncate && 'block truncate')}
      >
        {name}
      </span>
    </ReferenceTooltip>
  )
}
