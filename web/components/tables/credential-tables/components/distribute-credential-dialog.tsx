import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Building2Icon, LockIcon, XCircleIcon } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useCredentialStore } from '../credential-store'
import type { DialogProps } from '@radix-ui/react-dialog'
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion'
import WorkspaceSelector from './workspace-selector'
import { cn } from '@/lib/utils'
import { useCheckCredentialBeforeDistribute, useGetListCredentialTenantJoins, useOperateCredentialTenantJoins } from '@/services/credentials'
import Loading from '@/components/loading'
import type { WorkspaceWithTenantJoinId } from '@/types/credential'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'
import type { DeleteCredentialWithUsageCheckReplyItem, OperateCredentialTenantJoinsRequest } from '@/server/api/plugin_manager'
import { Badge } from '@/components/ui/badge'

type DistributeCredentialProps = {
  type: 'tools' | 'models'
}

const DistributeCredential = (props: DistributeCredentialProps) => {
  const [open, setOpen] = useState(false)
  const [items, setItems] = useState<DeleteCredentialWithUsageCheckReplyItem[]>()
  return <>
    <DistributeCredentialDialog onConfirm={(v) => {
      setOpen(true)
      setItems(v)
    }} />
    <DistributeCredentialConfirmDialog type={props.type} deletedWorkspaceItems={items!} open={open} onOpenChange={setOpen} />
  </>
}
export default DistributeCredential

type DistributeCredentialDialogProps = {
  onConfirm?: (items: DeleteCredentialWithUsageCheckReplyItem[]) => void
}
function DistributeCredentialDialog(props: DistributeCredentialDialogProps) {
  const { t } = useTranslation()
  const showDistributeCredentialDialog = useCredentialStore(s => s.showDistributeCredentialDialog)
  const setShowDistributeCredentialDialog = useCredentialStore(s => s.setShowDistributeCredentialDialog)
  const credentialItem = useCredentialStore(s => s.credential)
  const selectedWorkspaces = useCredentialStore(s => s.credentialSelectedWorkspace)
  const setCredentialSelectedWorkspace = useCredentialStore(s => s.setCredentialSelectedWorkspace)
  const deletedWorkspaces = useCredentialStore(s => s.credentialDeletedWorkspaces)
  const setCredentialDeletedWorkspaces = useCredentialStore(s => s.setCredentialDeletedWorkspaces)
  const isDistributeAllWorkspace = useCredentialStore(s => s.isDistributeAllWorkspace)
  const setIsDistributeAllWorkspace = useCredentialStore(s => s.setIsDistributeAllWorkspace)
  const { isLoading: isLoadingDistributedWorkspaces, data: distributedWorkspaces } = useGetListCredentialTenantJoins(credentialItem?.id, showDistributeCredentialDialog)
  const { isPending, mutateAsync: checkCredentialBeforeDistribute } = useCheckCredentialBeforeDistribute()
  const { isPending: isDistributing, mutateAsync: distributeCredential } = useOperateCredentialTenantJoins()

  const [isAll, setIsAll] = useState(isDistributeAllWorkspace)
  useEffect(() => {
    setIsAll(isDistributeAllWorkspace)
  }, [isDistributeAllWorkspace])
  const handleConfirmDistribute = useCallback(async () => {
    const submitData: OperateCredentialTenantJoinsRequest = {
      isAll,
      credentialId: credentialItem?.id,
      batchDeleteIds: undefined,
      batchCreateCredentialTenantJoins: undefined,
    }
    if (!isAll) {
      const filteredDeletedWorkspaces = deletedWorkspaces.filter(ws => !selectedWorkspaces.some(item => item.id === ws.id))
      submitData.batchDeleteIds = filteredDeletedWorkspaces.map(ws => ws.tenantJoinId!)
      submitData.batchCreateCredentialTenantJoins = selectedWorkspaces.map(workspace => ({
        displayName: credentialItem?.displayName,
        allocatedTenant: workspace.id,
        credentialId: credentialItem?.id,
      }))
    }
    await distributeCredential(submitData)
    setCredentialSelectedWorkspace([])
    setCredentialDeletedWorkspaces([])
    toast.success(t('distribute.success', { ns: 'credentials' }))
    setShowDistributeCredentialDialog(false)
  }, [isAll, credentialItem?.id, credentialItem?.displayName, distributeCredential, setCredentialSelectedWorkspace, setCredentialDeletedWorkspaces, t, setShowDistributeCredentialDialog, deletedWorkspaces, selectedWorkspaces])

  const handleConfirm = useCallback(async () => {
    if (isPending) return
    if (isAll) {
      handleConfirmDistribute()
    }
    else {
      const filteredDeletedWorkspaces = deletedWorkspaces.filter(ws => !selectedWorkspaces.some(item => item.id === ws.id))
      const res = await checkCredentialBeforeDistribute(filteredDeletedWorkspaces.map(ws => ws.tenantJoinId!))
      setShowDistributeCredentialDialog(false)
      if (res.items && res.items.length > 0)
        props.onConfirm?.(res.items)
      else handleConfirmDistribute()
    }
    setIsDistributeAllWorkspace(isAll)
  }, [isPending, setIsDistributeAllWorkspace, isAll, deletedWorkspaces, checkCredentialBeforeDistribute, setShowDistributeCredentialDialog, props, handleConfirmDistribute, selectedWorkspaces])
  useEffect(() => {
    !isDistributeAllWorkspace
      && setCredentialSelectedWorkspace(distributedWorkspaces?.credentialTenantJoins?.map((item) => {
        return {
          ...item.workspace,
          tenantJoinId: item.id,
        } as WorkspaceWithTenantJoinId
      }) ?? [])
  }, [distributedWorkspaces, isDistributeAllWorkspace, setCredentialSelectedWorkspace])

  return (
    <Dialog open={showDistributeCredentialDialog} onOpenChange={() => {
      setShowDistributeCredentialDialog(false)
    }}>
      <DialogContent onPointerDownOutside={(e) => {
        e.stopPropagation()
        e.preventDefault()
      }}>
        <DialogHeader>
          <DialogTitle>{t('distribute.title', { ns: 'credentials' })}</DialogTitle>
          <DialogDescription>{t('distribute.description', { ns: 'credentials' })}</DialogDescription>
        </DialogHeader>
        <div className='flex flex-col gap-y-4'>
          <div onClick={() => {
            setIsAll(true)
          }} className={cn('flex items-center space-x-2 rounded-xl border border-gray-200 p-3 hover:border-primary', isAll && 'border-primary')}>
            <Building2Icon className='h-4 w-4' />
            <span className='system-sm'>{t('distribute.allWorkspaces', { ns: 'credentials' })}</span>
          </div>
          <div onClick={() => {
            if (isLoadingDistributedWorkspaces)
              return
            setIsAll(false)
            setCredentialDeletedWorkspaces(distributedWorkspaces?.credentialTenantJoins?.map((item) => {
              return {
                ...item.workspace,
                tenantJoinId: item.id,
              } as WorkspaceWithTenantJoinId
            }) ?? [])
          }} className={cn('rounded-xl border border-gray-200 hover:border-primary', !isAll && 'border-primary', isLoadingDistributedWorkspaces && 'cursor-not-allowed')}>
            <div className='flex items-center justify-between'>
              <div className='flex items-center gap-x-2 p-3'>
                <LockIcon className='h-4 w-4' />
                <span className='system-sm'>{t('distribute.specificWorkspaces', { ns: 'credentials' })}</span>
              </div>
              {!isAll && <div className='px-1'>
                <WorkspaceSelector />
              </div>}
            </div>
            {!isAll && <div className='p-[2px]'>
              {isLoadingDistributedWorkspaces && <Loading />}
              {!isLoadingDistributedWorkspaces && <div className='rounded-xl bg-gray-50 p-2'>
                <p className='m-0 text-xs text-muted-foreground'>{t('distribute.selectedWorkspaces', {
                  ns: 'credentials',
                  count: selectedWorkspaces.length ?? 0,
                })}</p>
                <div className='max-h-64 overflow-y-auto'>
                  <div className='flex flex-wrap gap-1'>
                    {selectedWorkspaces.map(workspace => (<div key={workspace.id} className='group flex max-w-[155px] items-center gap-x-2 rounded-full border border-gray-100 bg-white p-1 shadow-xs'>
                      <Avatar className='h-4 w-4 shrink-0'>
                        <AvatarFallback className='bg-primary text-xs text-white uppercase'>{workspace.name?.[0]}</AvatarFallback>
                      </Avatar>
                      <div className='grow truncate system-sm'>{workspace.name}</div>
                      <XCircleIcon className='h-4 w-4 shrink-0 cursor-pointer' onClick={() => {
                        setCredentialDeletedWorkspaces([...deletedWorkspaces, workspace])
                        setCredentialSelectedWorkspace(selectedWorkspaces.filter(item => item.id !== workspace.id))
                      }} />
                    </div>))}
                  </div>
                </div>
              </div>}
            </div>}
          </div>
        </div>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant='secondary'>{t('cancel', { ns: 'common' })}</Button>
          </DialogClose>
          <Button loading={isDistributing || isPending} onClick={handleConfirm}>{t('distribute', { ns: 'common' })}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog >
  )
}

type DistributeCredentialConfirmDialogProps = DialogProps & {
  type: 'tools' | 'models'
  deletedWorkspaceItems: DeleteCredentialWithUsageCheckReplyItem[]
}
function DistributeCredentialConfirmDialog(props: DistributeCredentialConfirmDialogProps) {
  const { deletedWorkspaceItems = [] } = props
  const { t } = useTranslation()
  const credentialItem = useCredentialStore(s => s.credential)
  const isDistributeAllWorkspace = useCredentialStore(s => s.isDistributeAllWorkspace)
  const selectedWorkspaces = useCredentialStore(s => s.credentialSelectedWorkspace)
  const deletedWorkspaces = useCredentialStore(s => s.credentialDeletedWorkspaces)
  const setCredentialDeletedWorkspaces = useCredentialStore(s => s.setCredentialDeletedWorkspaces)
  const setCredentialSelectedWorkspace = useCredentialStore(s => s.setCredentialSelectedWorkspace)
  const setIsDistributeAllWorkspace = useCredentialStore(s => s.setIsDistributeAllWorkspace)

  const { isPending, mutateAsync: distributeCredential } = useOperateCredentialTenantJoins()

  const handleConfirmDistribute = useCallback(async () => {
    const submitData: OperateCredentialTenantJoinsRequest = {
      isAll: isDistributeAllWorkspace,
      credentialId: credentialItem?.id,
      batchDeleteIds: undefined,
      batchCreateCredentialTenantJoins: undefined,
    }
    if (!isDistributeAllWorkspace) {
      const filteredDeletedWorkspaces = deletedWorkspaces.filter(ws => !selectedWorkspaces.some(item => item.id === ws.id))
      submitData.batchDeleteIds = filteredDeletedWorkspaces.map(ws => ws.tenantJoinId!)
      submitData.batchCreateCredentialTenantJoins = selectedWorkspaces.map(workspace => ({
        displayName: credentialItem?.displayName,
        allocatedTenant: workspace.id,
        credentialId: credentialItem?.id,
      }))
    }
    await distributeCredential(submitData)
    toast.success(t('distribute.success', { ns: 'credentials' }))
    props.onOpenChange?.(false)
    setCredentialDeletedWorkspaces([])
    setCredentialSelectedWorkspace([])
  }, [distributeCredential, isDistributeAllWorkspace, credentialItem?.id, credentialItem?.displayName, deletedWorkspaces, selectedWorkspaces, t, props, setCredentialDeletedWorkspaces, setCredentialSelectedWorkspace, setIsDistributeAllWorkspace])

  const filteredDeletedWorkspaceItems = useMemo(() => {
    if (props.type === 'tools')
      return deletedWorkspaceItems.filter(item => !!item.workflows?.length)

    return deletedWorkspaceItems
  }, [props.type, deletedWorkspaceItems])

  return <Dialog open={props.open} onOpenChange={(v) => {
    props.onOpenChange?.(v)
    setCredentialDeletedWorkspaces([])
    setCredentialSelectedWorkspace([])
    setIsDistributeAllWorkspace(false)
  }}>
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{t('distribute.confirmTitle', { ns: 'credentials' })}</DialogTitle>
        {
          !filteredDeletedWorkspaceItems.length && <DialogDescription>{t('delete.deleteNoWorkspaces', { ns: 'credentials' })}</DialogDescription>
        }
        {props.type === 'tools' && !!filteredDeletedWorkspaceItems.length && <DialogDescription>{t('distribute.confirmDescriptionForTools', {
          ns: 'credentials',
          credentialName: credentialItem?.displayName,
          pluginName: credentialItem?.pluginName || credentialItem?.pluginId,
          interpolation: { escapeValue: false },
        })}</DialogDescription>}
        {props.type === 'models' && !!filteredDeletedWorkspaceItems.length && <DialogDescription>{t('distribute.confirmDescriptionForModels', {
          ns: 'credentials',
          credentialName: credentialItem?.displayName,
          interpolation: { escapeValue: false },
        })}</DialogDescription>}
      </DialogHeader>
      {props.type === 'tools' && <ToolsConfirmList deletedWorkspaceItems={filteredDeletedWorkspaceItems} />}
      {props.type === 'models' && <ModelsConfirmList deletedWorkspaceItems={filteredDeletedWorkspaceItems} />}
      <DialogFooter>
        <DialogClose asChild>
          <Button variant='secondary'>{t('cancel', { ns: 'common' })}</Button>
        </DialogClose>
        <Button loading={isPending} disabled={isPending} onClick={handleConfirmDistribute}>{t('confirm', { ns: 'common' })}</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog >
}

type ToolsConfirmListProps = {
  deletedWorkspaceItems: DeleteCredentialWithUsageCheckReplyItem[]
}
function ToolsConfirmList(props: ToolsConfirmListProps) {
  const { t } = useTranslation()
  const { deletedWorkspaceItems } = props
  return <div>
    <div className='max-h-[500px] overflow-y-auto'>
      <Accordion type='single' collapsible className='w-full'>
        {deletedWorkspaceItems?.map((item) => {
          return <AccordionItem key={item.workspace?.id} value={`item-${item.workspace?.id}`}>
            <AccordionTrigger className='flex items-center justify-start gap-x-2'>
              <Avatar className='h-6 w-6 shrink-0'>
                <AvatarFallback className='bg-primary text-xs text-white uppercase'>{item.workspace?.name?.[0]}</AvatarFallback>
              </Avatar>
              <div className='text-sm text-muted-foreground'>
                <span>{item.workspace?.name}</span>
                {item.isDefault && <Badge variant='outline' className='ml-1 rounded-sm text-muted-foreground'>{t('delete.defaultCredential', { ns: 'credentials' })}</Badge>}
              </div>
            </AccordionTrigger>
            <AccordionContent>
              {item.workflows?.map(workflow => (<div className='flex items-center gap-x-2'>
                <Avatar className='h-4 w-4 shrink-0'>
                  <AvatarFallback className='bg-primary text-xs text-white uppercase'>{workflow?.appName?.[0]}</AvatarFallback>
                </Avatar>
                <div className='grow truncate text-sm'>{workflow?.appName}</div>
              </div>))}
            </AccordionContent>
          </AccordionItem>
        })}
      </Accordion>
    </div>
  </div>
}

type ModelsConfirmListProps = {
  deletedWorkspaceItems: DeleteCredentialWithUsageCheckReplyItem[]
}
function ModelsConfirmList(props: ModelsConfirmListProps) {
  const { t } = useTranslation()
  const { deletedWorkspaceItems } = props
  return <div>
    <div className='max-h-[500px] overflow-y-auto'>
      {deletedWorkspaceItems?.map((item) => {
        return <div key={item.workspace?.id} className='my-2 flex items-center gap-2'>
          <Avatar className='h-6 w-6 shrink-0'>
            <AvatarFallback className='bg-primary text-xs text-white uppercase'>{item.workspace?.name?.[0]}</AvatarFallback>
          </Avatar>
          <div className='grow truncate text-sm'>
            <span>{item.workspace?.name}</span>
            {item.isDefault && <Badge variant='outline' className='ml-1 rounded-sm text-muted-foreground'>{t('delete.defaultCredential', { ns: 'credentials' })}</Badge>}
          </div>
        </div>
      })}
    </div>
  </div>
}
