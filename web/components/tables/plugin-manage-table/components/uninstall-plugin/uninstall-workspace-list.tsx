'use client'
import { useTranslation } from 'react-i18next'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import type { PluginItem } from '@/server/api/plugin_manager'
import { useGetPluginInstalledWorkspaces } from '@/services/plugin-manage'
import Loading from '@/components/loading'

type UninstallWorkspaceListProps = {
  plugin: PluginItem
}

const UninstallWorkspaceList = ({ plugin }: UninstallWorkspaceListProps) => {
  const { t } = useTranslation()
  const { data, isLoading } = useGetPluginInstalledWorkspaces(plugin.pluginUniqueIdentifier!, true)

  const workspaces = data?.data ?? []

  if (isLoading)
    return <Loading />

  if (workspaces.length === 0) {
    return (
      <div className='py-8 text-center text-sm text-muted-foreground'>
        {t('uninstall.noWorkspaces', { ns: 'pluginManage' })}
      </div>
    )
  }

  return (
    <ScrollArea className='h-64 rounded-md border border-dashed border-gray-200 p-2'>
      <div className='flex flex-col gap-2'>
        {workspaces.map(workspace => (
          <div key={workspace.id} className='inline-flex items-center gap-x-2 rounded-md p-2 hover:bg-gray-50'>
            <Avatar className="h-6 w-6 shrink-0 rounded-md bg-primary">
              <AvatarFallback className="bg-primary text-xs text-primary-foreground uppercase">
                {workspace.name?.[0]}
              </AvatarFallback>
            </Avatar>
            <span>{workspace.name}</span>
          </div>
        ))}
      </div>
    </ScrollArea>
  )
}

export default UninstallWorkspaceList
