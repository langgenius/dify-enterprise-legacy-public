'use client'
import { useTranslation } from 'react-i18next'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import type { ListInstalledWorkspaceItem, PluginItem } from '@/server/api/plugin_manager'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'

type DeleteFromWorkspaceConfirmProps = {
  plugin: PluginItem
  open: boolean
  setOpen: (open: boolean) => void
  deletedWorkspaces: ListInstalledWorkspaceItem[]
  onConfirm: () => void
}

const DeleteFromWorkspaceConfirm = ({ deletedWorkspaces, plugin, onConfirm, open, setOpen }: DeleteFromWorkspaceConfirmProps) => {
  const { t } = useTranslation()
  return <Dialog modal open={open} onOpenChange={setOpen}>
    <DialogContent className='w-[768px] max-w-none'>
      <DialogHeader>
        <DialogTitle>{t('uninstallFromWorkspace.title', {
          ns: 'pluginManage',
          pluginCategory: t(`category.${plugin.category?.toLocaleLowerCase()}`, { ns: 'pluginManage' }),
        })}</DialogTitle>
        <DialogDescription>{t('uninstall.affectedWorkspaces', {
          ns: 'pluginManage',
          pluginName: plugin.pluginName,
        })}</DialogDescription>
      </DialogHeader>
      <ScrollArea className='h-64 rounded-md border border-dashed border-gray-200 p-2'>
        <div className='flex flex-col gap-2'>
          {deletedWorkspaces.map(workspace => (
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
      <DialogFooter>
        <DialogClose asChild>
          <Button variant='outline'>{t('cancel', { ns: 'common' })}</Button>
        </DialogClose>
        <Button variant='default' onClick={onConfirm}>{t('confirm', { ns: 'common' })}</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
}

export default DeleteFromWorkspaceConfirm
