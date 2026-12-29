import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { memo, useCallback, useMemo } from 'react'
import { useCredentialStore } from '../credential-store'
import { useCheckCredentialBeforeDelete, useDeleteCredential } from '@/services/credentials'
import { toast } from 'sonner'
import Loading from '@/components/loading'
import { useTranslation } from 'react-i18next'
import type { DeleteCredentialWithUsageCheckReplyItem } from '@/server/api/plugin_manager'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Badge } from '@/components/ui/badge'

type DeleteCredentialDialogProps = {
  type: 'tools' | 'models'
}

function DeleteCredentialConfirmDialog(props: DeleteCredentialDialogProps) {
  const { t } = useTranslation()
  const showDeleteCredentialDialog = useCredentialStore(s => s.showDeleteCredentialDialog)
  const setShowDeleteCredentialDialog = useCredentialStore(s => s.setShowDeleteCredentialDialog)
  const credentialItem = useCredentialStore(s => s.credential)

  const { isLoading, data: workspaceList } = useCheckCredentialBeforeDelete(credentialItem?.id, showDeleteCredentialDialog)
  const { isPending, mutateAsync: deleteCredential } = useDeleteCredential()
  const filteredWorkspaceList = useMemo(() => {
    const { items = [] } = workspaceList ?? {}
    return items
  }, [workspaceList])

  const handleDelete = useCallback(async () => {
    if (!credentialItem) return
    await deleteCredential(credentialItem.id!)
    toast.success(t('delete.success', { ns: 'credentials' }))
    setShowDeleteCredentialDialog(false)
  }, [credentialItem, deleteCredential, setShowDeleteCredentialDialog, t])
  return <Dialog open={showDeleteCredentialDialog} onOpenChange={setShowDeleteCredentialDialog}>
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{t('delete.title', { ns: 'credentials' })}</DialogTitle>
        {
          !!filteredWorkspaceList.length && props.type === 'tools' && (
            <DialogDescription>{t('delete.toolDescription',
              {
                ns: 'credentials',
                credentialName: credentialItem?.displayName ?? '',
                interpolation: { escapeValue: false },
                pluginName: credentialItem?.pluginName ?? credentialItem?.pluginId ?? '',
              })}</DialogDescription>
          )
        }
        {
          !!filteredWorkspaceList.length && props.type === 'models' && (
            <DialogDescription>{t('delete.description',
              {
                ns: 'credentials',
                credentialName: credentialItem?.displayName ?? '',
                interpolation: { escapeValue: false },
              })}</DialogDescription>
          )
        }
      </DialogHeader>
      <ScrollArea className='max-h-96'>
        {isLoading && <Loading />}
        {!isLoading && !filteredWorkspaceList.length
          ? <div className='py-4 text-sm text-muted-foreground'>{t('delete.deleteNoWorkspaces', { ns: 'credentials' })}</div>
          : <>
            {!isLoading && props.type === 'tools' && <ToolsConfirmList workspaceList={filteredWorkspaceList} />}
            {!isLoading && props.type === 'models' && <ModelsConfirmList workspaceList={filteredWorkspaceList} />}
          </>
        }
      </ScrollArea>
      <DialogFooter>
        <DialogClose asChild>
          <Button variant='secondary'>{t('cancel', { ns: 'common' })}</Button>
        </DialogClose>
        <Button loading={isPending} disabled={isPending} variant='destructive' onClick={handleDelete}>{t('confirm', { ns: 'common' })}</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
}

export default memo(DeleteCredentialConfirmDialog)

type ToolsConfirmListProps = {
  workspaceList: DeleteCredentialWithUsageCheckReplyItem[]
}
function ToolsConfirmList(props: ToolsConfirmListProps) {
  const { t } = useTranslation()
  const { workspaceList } = props
  return <Accordion type='single' collapsible className='w-full'>
    {workspaceList?.map((workspace) => {
      if (!workspace.workflows?.length) {
        return <div key={workspace.workspace?.id} className='my-2 flex items-center gap-2 py-2'>
          <Avatar className='h-6 w-6 shrink-0 rounded-lg'>
            <AvatarFallback className='rounded-lg bg-primary text-xs text-white uppercase'>{workspace.workspace?.name?.[0]}</AvatarFallback>
          </Avatar>
          <div className='text-sm'>
            <span>{workspace.workspace?.name}</span>
            {workspace.isDefault && <Badge variant='outline' className='ml-1 rounded-sm text-muted-foreground'>{t('delete.defaultCredential', { ns: 'credentials' })}</Badge>}
          </div>
        </div>
      }
      return <AccordionItem className='border-b-transparent' key={workspace.workspace?.id} value={`item-${workspace.workspace?.id}`}>
        <AccordionTrigger className='flex items-center justify-start gap-x-2 hover:no-underline'>
          <Avatar className='h-6 w-6 shrink-0 rounded-lg'>
            <AvatarFallback className='rounded-lg bg-primary text-xs text-white uppercase'>{workspace.workspace?.name?.[0]}</AvatarFallback>
          </Avatar>
          <div className='text-sm'>
            <span>{workspace.workspace?.name}</span>
            {workspace.isDefault && <Badge variant='outline' className='ml-1 rounded-sm text-muted-foreground'>{t('delete.defaultCredential', { ns: 'credentials' })}</Badge>}
          </div>
        </AccordionTrigger>
        <AccordionContent>
          <div className='flex flex-wrap gap-1'>
            {workspace.workflows?.map(flows => <div className='group flex max-w-[155px] items-center gap-x-1 rounded-full border border-gray-100 bg-white p-1 shadow-xs'>
              <Avatar className='h-4 w-4 shrink-0'>
                <AvatarFallback className='bg-blue-400 text-xs'>{flows?.appName?.[0]}</AvatarFallback>
              </Avatar>
              <div className='grow truncate system-sm'>{flows?.appName}</div>
            </div>)}
          </div>
        </AccordionContent>
      </AccordionItem>
    })}
  </Accordion>
}

type ModelsConfirmListProps = {
  workspaceList: DeleteCredentialWithUsageCheckReplyItem[]
}
function ModelsConfirmList(props: ModelsConfirmListProps) {
  const { t } = useTranslation()
  const { workspaceList } = props
  return <div>
    {workspaceList?.map((item) => {
      return <div key={item.workspace?.id} className='my-2 flex items-center gap-2'>
        <Avatar className='h-6 w-6 shrink-0 rounded-lg'>
          <AvatarFallback className='rounded-lg bg-primary text-xs text-white uppercase'>{item.workspace?.name?.[0]}</AvatarFallback>
        </Avatar>
        <div className='grow truncate text-sm'>
          <span>{item.workspace?.name}</span>
          {item.isDefault && <Badge variant='outline' className='ml-1 rounded-sm text-muted-foreground'>{t('delete.defaultCredential', { ns: 'credentials' })}</Badge>}
        </div>
      </div>
    })}
  </div>
}
