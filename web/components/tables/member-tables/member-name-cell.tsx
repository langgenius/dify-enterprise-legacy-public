import MemberIdentity from '@/components/base/member-identity'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'
import type { Account } from '@/server/api/enterprise'

export default function MemberNameCell({ account }: { account: Account | undefined }) {
  const { name, email } = account ?? {}
  const identity = <MemberIdentity name={name} email={email} />
  if (!name && !email)
    return identity

  return (
    <Tooltip disableHoverableContent>
      <TooltipTrigger asChild>
        <div
          tabIndex={0}
          className="-mx-2 rounded-sm px-2 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary/60"
        >
          {identity}
        </div>
      </TooltipTrigger>
      <TooltipContent
        side="top"
        align="start"
        collisionPadding={8}
        className={cn(
          'max-w-[min(24rem,var(--radix-tooltip-content-available-width))]',
          'min-w-[min(var(--radix-tooltip-trigger-width),var(--radix-tooltip-content-available-width))]',
          // Radix renders the tooltip inside a popper wrapper positioned above
          // the trigger; disabling pointer events on the wrapper prevents it
          // from intercepting hover/clicks aimed at the row above.
          'text-sm wrap-anywhere whitespace-normal [[data-radix-popper-content-wrapper]:has(>&)]:pointer-events-none',
        )}
      >
        <div className="font-medium">{name || email}</div>
        {name && email && name !== email && <div className="text-muted-foreground">{email}</div>}
      </TooltipContent>
    </Tooltip>
  )
}
