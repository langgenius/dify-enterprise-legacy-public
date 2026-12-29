'use client'
import { useTranslation } from 'react-i18next'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import type { PluginItem, Workflow } from '@/server/api/plugin_manager'
import { useGetPluginInstalledWorkspacesAndWorkflows } from '@/services/plugin-manage'
import Loading from '@/components/loading'
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion'
import { cn } from '@/lib/utils'

type UninstallWorkspaceAppsListProps = {
  plugin: PluginItem
}

const UninstallWorkspaceAppsList = ({ plugin }: UninstallWorkspaceAppsListProps) => {
  const { t } = useTranslation()
  const { data, isLoading } = useGetPluginInstalledWorkspacesAndWorkflows(plugin.pluginUniqueIdentifier!, true)

  const workspaceData = data?.data ?? []

  if (isLoading)
    return <Loading />

  if (workspaceData.length === 0) {
    return (
      <div className='py-8 text-center text-sm text-muted-foreground'>
        {t('uninstall.noWorkspaces', { ns: 'pluginManage' })}
      </div>
    )
  }

  return (
    <ScrollArea className='h-64 rounded-md border border-dashed border-gray-200 p-2'>
      <Accordion type='single' collapsible className='w-full'>
        {workspaceData.map((item) => {
          const workspace = item.workspace
          const apps: Workflow[] = []
          const ragPipelines: Workflow[] = []
          const workflows = item.workflows ?? []
          workflows.forEach((workflow) => {
            if (workflow.type === 'rag-pipeline')
              ragPipelines.push(workflow)
            else
              apps.push(workflow)
          })
          if (!workspace)
            return null

          return (
            <AccordionItem className='border-b-transparent' key={workspace.id} value={`workspace-${workspace.id}`}>
              <AccordionTrigger className='flex items-center justify-start gap-x-2 hover:no-underline'>
                <Avatar className='h-6 w-6 shrink-0 bg-primary'>
                  <AvatarFallback className='bg-primary text-xs text-primary-foreground uppercase'>
                    {workspace.name?.[0]}
                  </AvatarFallback>
                </Avatar>
                <div className='text-sm'>{workspace.name}</div>
                {workflows.length > 0 && (
                  <span className='ml-auto text-xs text-muted-foreground'>
                    {t('uninstall.appsCount', {
                      ns: 'pluginManage',
                      count: apps.length,
                    })}
                    {ragPipelines.length > 0 && (
                      t('uninstall.ragPipelinesCount', {
                        ns: 'pluginManage',
                        count: ragPipelines.length,
                      })
                    )}
                  </span>
                )}
              </AccordionTrigger>
              <AccordionContent>
                {workflows.length === 0 ? (
                  <div className='py-2 text-sm text-muted-foreground'>
                    {t('uninstall.noWorkflows', { ns: 'pluginManage' })}
                  </div>
                ) : (
                  <div>
                    {apps.length > 0 && <>
                      <p className='my-2 text-sm text-muted-foreground'>{t('uninstall.apps', { ns: 'pluginManage' })}</p>
                      <div className='flex flex-wrap gap-2'>
                        {apps.map(workflow => (
                          <div key={workflow.appId} className='group flex max-w-[155px] items-center gap-x-1 rounded-full border border-gray-100 bg-white px-2 py-1 shadow-xs'>
                            <div className={cn('inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-sm bg-primary')} style={{ backgroundColor: workflow.appIconBackground }}>
                              {workflow.appIcon && <span>{workflow.appIcon}</span>}
                              {!workflow.appIcon
                                && <Avatar className='h-4 w-4 shrink-0 bg-transparent'>
                                  <AvatarFallback className='bg-transparent text-primary-foreground'>{workflow.appName?.[0]}</AvatarFallback>
                                </Avatar>
                              }
                            </div>
                            <div className='grow truncate pr-2 text-sm text-muted-foreground'>{workflow.appName}</div>
                          </div>
                        ))}
                      </div>
                    </>}
                    {
                      ragPipelines.length > 0 && <>
                        <p className='my-2 text-sm text-muted-foreground'>{t('uninstall.ragPipelines', { ns: 'pluginManage' })}</p>
                        <div className='flex flex-wrap gap-2'>
                          {ragPipelines.map(workflow => (
                            <div key={workflow.appId} className='group flex max-w-[155px] items-center gap-x-1 rounded-full border border-primary/10 bg-primary/10 px-2 py-1 shadow-xs'>
                              <div className={cn('inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-sm bg-primary')} style={{ backgroundColor: workflow.appIconBackground }}>
                                {workflow.appIcon && <span>{workflow.appIcon}</span>}
                                {!workflow.appIcon
                                  && <Avatar className='h-4 w-4 shrink-0 bg-transparent'>
                                    <AvatarFallback className='bg-transparent text-primary-foreground'>{workflow.appName?.[0]}</AvatarFallback>
                                  </Avatar>
                                }
                              </div>
                              <div className='grow truncate pr-2 text-sm text-muted-foreground'>{workflow.appName}</div>
                            </div>
                          ))}
                        </div>
                      </>
                    }
                  </div>
                )}
              </AccordionContent>
            </AccordionItem>
          )
        })}
      </Accordion>
    </ScrollArea>
  )
}

export default UninstallWorkspaceAppsList
