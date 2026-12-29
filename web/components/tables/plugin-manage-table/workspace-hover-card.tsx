import type { FC, PropsWithChildren } from 'react'
import React, { useState } from 'react'

import type { PluginItem } from '@/server/api/plugin_manager'
import { useGetPluginInstalledWorkspaces } from '@/services/plugin-manage'
import Loading from '@/components/loading'
import { useTranslation } from 'react-i18next'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { ScrollArea } from '@/components/ui/scroll-area'
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card'

const WorkspaceHoverCard: FC<PropsWithChildren<{ pluginUniqueIdentifier: PluginItem['pluginUniqueIdentifier'] }>> = ({
  pluginUniqueIdentifier,
  children,
}) => {
  const [open, setOpen] = useState(false)
  const { t } = useTranslation()
  const { data: installedWorkspaces, isLoading } = useGetPluginInstalledWorkspaces(pluginUniqueIdentifier || '', open)

  const workspaces = installedWorkspaces?.data || []

  return (
    <HoverCard open={open} onOpenChange={setOpen}>
      <HoverCardTrigger asChild>
        {children}
      </HoverCardTrigger>
      <HoverCardContent className="w-64 p-2">
        <ScrollArea className='flex max-h-64 w-full flex-col'>
          {isLoading ? (
            <div className="flex items-center justify-center p-4">
              <Loading />
            </div>
          ) : workspaces.length === 0 ? (
            <div className="p-4 text-muted-foreground">{t('table.noWorkspaces', { ns: 'pluginManage' })}</div>
          ) : (
            <div className="flex max-w-full flex-col gap-4">
              {workspaces.map(workspace => (
                <div key={workspace.id} className='flex max-w-64 items-center gap-x-2 px-2'>
                  <Avatar className="h-6 w-6 shrink-0 rounded-full">
                    <AvatarFallback
                      className="truncate rounded-md bg-primary text-sm text-primary-foreground uppercase"
                    >
                      {workspace.name?.[0]}
                    </AvatarFallback>
                  </Avatar>
                  <div className='grow truncate'>
                    {workspace.name}
                  </div>
                </div>
              ))}
            </div>
          )}
        </ScrollArea>
      </HoverCardContent>
    </HoverCard>
  )
}

export default React.memo(WorkspaceHoverCard)
