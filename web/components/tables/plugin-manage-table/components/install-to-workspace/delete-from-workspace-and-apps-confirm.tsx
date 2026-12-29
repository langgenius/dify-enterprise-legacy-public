'use client'
import { useTranslation } from 'react-i18next'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import type { ListInstalledWorkspaceItem, PluginItem, Workflow } from '@/server/api/plugin_manager'
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion'
import { cn } from '@/lib/utils'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { PluginCategoryEnum, useListUsedWorkflows } from '@/services/plugin-manage'
import Loading from '@/components/loading'
import { useState } from 'react'

type DeleteFromWorkspaceAndAppsConfirmProps = {
  plugin: PluginItem
  deletedWorkspaces: ListInstalledWorkspaceItem[]
  open: boolean
  setOpen: (open: boolean) => void
  onConfirm: () => void
}

const DeleteFromWorkspaceAndAppsConfirm = ({ deletedWorkspaces, plugin, open, setOpen, onConfirm }: DeleteFromWorkspaceAndAppsConfirmProps) => {
  const { t } = useTranslation()
  const [accordionValue, setAccordionValue] = useState<string | undefined>(undefined)

  const isTrigger = PluginCategoryEnum.TRIGGER.toLocaleUpperCase() === plugin.category?.toLocaleUpperCase()
  return <Dialog modal open={open} onOpenChange={setOpen}>
    <DialogContent className='w-[768px] max-w-none'>
      <DialogHeader>
        <DialogTitle>{t('uninstallFromWorkspace.title', {
          ns: 'pluginManage',
          pluginCategory: t(`category.${plugin.category?.toLocaleLowerCase()}`, { ns: 'pluginManage' }),
        })}</DialogTitle>
        <DialogDescription>{isTrigger
          ? t('uninstall.affectedApps', {
            ns: 'pluginManage',
            pluginName: plugin.pluginName,
          })
          : t('uninstall.affectedAppsAndRagPipelines', {
            ns: 'pluginManage',
            pluginName: plugin.pluginName,
          })}
        </DialogDescription>
      </DialogHeader>
      <ScrollArea className='h-64 rounded-md border border-dashed border-gray-200 p-2'>
        <Accordion value={accordionValue} onValueChange={setAccordionValue} type='single' collapsible className='w-full'>
          {deletedWorkspaces.map((workspace) => {
            return (
              <AccordionItem className='border-b-transparent' key={workspace.id} value={`workspace-${workspace.id}`}>
                <AccordionTrigger className='flex items-center justify-start gap-x-2 hover:no-underline'>
                  <Avatar className='h-6 w-6 shrink-0 bg-primary'>
                    <AvatarFallback className='bg-primary text-xs text-primary-foreground uppercase'>
                      {workspace.name?.[0]}
                    </AvatarFallback>
                  </Avatar>
                  <div className='text-sm'>{workspace.name}</div>
                </AccordionTrigger>
                <AccordionContent>
                  <WorkflowList plugin={plugin} workspace={workspace} show={accordionValue === `workspace-${workspace.id}`} />
                </AccordionContent>
              </AccordionItem>
            )
          })}
        </Accordion>
      </ScrollArea>
      <DialogFooter>
        <DialogClose asChild>
          <Button variant='outline'>{t('cancel', { ns: 'common' })}</Button>
        </DialogClose>
        <Button variant='default' onClick={onConfirm}>{t('confirm', { ns: 'common' })}</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
}

export default DeleteFromWorkspaceAndAppsConfirm

type WorkflowListProps = {
  plugin: PluginItem
  workspace: ListInstalledWorkspaceItem
  show: boolean
}
function WorkflowList({ plugin, workspace, show }: WorkflowListProps) {
  const { t } = useTranslation()
  const { data, isLoading } = useListUsedWorkflows({
    pluginUniqueIdentifier: plugin.pluginUniqueIdentifier!,
    tenantId: workspace.id,
  }, show)
  if (!show)
    return null
  if (isLoading)
    return <Loading />

  const apps: Workflow[] = []
  const ragPipelines: Workflow[] = []
  const workflows = data?.data ?? []
  workflows.forEach((workflow) => {
    if (workflow.type === 'rag-pipeline')
      ragPipelines.push(workflow)
    else
      apps.push(workflow)
  })
  if (workflows.length === 0) {
    <div className='py-2 text-sm text-muted-foreground'>
      {t('uninstall.noWorkflows', { ns: 'pluginManage' })}
    </div>
  }
  return (
    <div>
      {apps.length > 0 && <>
        <p className='my-2 text-sm text-muted-foreground'>{t('uninstall.apps', { ns: 'pluginManage' })}</p>
        <div className='flex flex-wrap gap-2'>
          {apps.map(workflow => (
            <div key={workflow.appId} className='group flex max-w-[155px] items-center gap-x-1 rounded-full border border-gray-100 bg-white px-2 py-1 shadow-xs'>
              <div className={cn('inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-sm bg-primary')} style={{ backgroundColor: workflow.appIconBackground }}>
                {workflow.appIcon && <span>{workflow.appIcon}</span>}
                {!workflow.appIcon
                  && <Avatar className='h-6 w-6 shrink-0 bg-transparent'>
                    <AvatarFallback className='bg-transparent text-primary-foreground'>{workflow.appName?.[0]}</AvatarFallback>
                  </Avatar>
                }
              </div>
              <div className='grow truncate pr-2'>{workflow.appName}</div>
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
                <div className={cn('inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-sm bg-primary')} style={{ backgroundColor: workflow.appIconBackground }}>
                  {workflow.appIcon && <span>{workflow.appIcon}</span>}
                  {!workflow.appIcon
                    && <Avatar className='h-6 w-6 shrink-0 bg-transparent'>
                      <AvatarFallback className='bg-transparent text-primary-foreground'>{workflow.appName?.[0]}</AvatarFallback>
                    </Avatar>
                  }
                </div>
                <div className='grow truncate pr-2'>{workflow.appName}</div>
              </div>
            ))}
          </div>
        </>
      }
    </div>
  )
}
