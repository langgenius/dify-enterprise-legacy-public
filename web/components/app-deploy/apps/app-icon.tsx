'use client'

import type { LucideIcon } from 'lucide-react'
import { Bot, FileText, MessageCircle, MessagesSquare, Workflow } from 'lucide-react'
import { useEmoji } from '@/hooks/use-emoji'
import { cn } from '@/lib/utils'
import type { AppType, DashboardApp } from '@/services/apps'

const typeIcons: Record<AppType, LucideIcon> = {
  APP_TYPE_UNSPECIFIED: MessageCircle,
  APP_TYPE_CHAT: MessageCircle,
  APP_TYPE_AGENT_CHAT: Bot,
  APP_TYPE_COMPLETION: FileText,
  APP_TYPE_ADVANCED_CHAT: MessagesSquare,
  APP_TYPE_WORKFLOW: Workflow,
  APP_TYPE_AGENT: Bot,
}

export function AppIcon({ app, className }: {
  app: DashboardApp
  className?: string
}) {
  const emoji = useEmoji(app.icon?.type === 'emoji' ? app.icon.value : undefined)
  if (emoji) {
    return (
      <span
        aria-hidden
        className={cn('flex size-9 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-muted text-lg leading-none', className)}
        style={app.icon?.background ? { backgroundColor: app.icon.background } : undefined}
      >
        {emoji}
      </span>
    )
  }
  // A server one release ahead can name a kind this build has no icon for.
  const Icon = typeIcons[app.type ?? 'APP_TYPE_UNSPECIFIED'] ?? MessageCircle
  return (
    <span aria-hidden className={cn('flex size-9 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground', className)}>
      <Icon className="size-1/2" />
    </span>
  )
}
