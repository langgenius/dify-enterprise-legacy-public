import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useTranslation } from 'react-i18next'
import { useWorkspaceStore } from '../store'
import { type ComponentProps, type FC, useCallback, useState } from 'react'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Button } from '@/components/ui/button'
import { useGetWorkspacePermission, useUpdateWorkspacePermission } from '@/services/workspaces'
import Loading from '@/components/loading'
import type { GetWorkspacePermissionReply } from '@/server/api/enterprise'

type WorkspacePermissionSettingDialogProps = ComponentProps<typeof Dialog>

const WorkspacePermissionSettingDialog: FC<WorkspacePermissionSettingDialogProps> = ({ open, onOpenChange }) => {
  const { t } = useTranslation()
  const { workspace } = useWorkspaceStore()
  const { isLoading, data: workspacePermission, isRefetching } = useGetWorkspacePermission({ id: workspace?.id }, Boolean(open && workspace?.id))
  if (!open) return null

  return <Dialog open={open} onOpenChange={onOpenChange}>
    <DialogContent className='w-3xl sm:max-w-none'>
      <DialogHeader>
        <DialogTitle>{t('permissions.title', { ns: 'workspace' })}</DialogTitle>
        <DialogDescription>{t('permissions.description', { ns: 'workspace' })}</DialogDescription>
      </DialogHeader>
      {isLoading || isRefetching
        ? <div className='flex h-64 items-center justify-center'>
          <Loading />
        </div>
        : <PermissionSettingContent defaultValue={workspacePermission} onSuccess={() => onOpenChange?.(false)} />}
    </DialogContent>
  </Dialog>
}

type PermissionSettingContentProps = {
  defaultValue: GetWorkspacePermissionReply | undefined
  onSuccess: () => void
}
function PermissionSettingContent({ defaultValue, onSuccess }: PermissionSettingContentProps) {
  const { t } = useTranslation()
  const { workspace } = useWorkspaceStore()
  const [inviteAllow, setInviteAllow] = useState(defaultValue?.permission?.allowMemberInvite !== false ? 'allow' : 'deny')
  const [transferAllow, setTransferAllow] = useState(defaultValue?.permission?.allowOwnerTransfer !== false ? 'allow' : 'deny')
  const { mutateAsync: updateWorkspacePermission, isPending: isUpdatingPermission } = useUpdateWorkspacePermission()
  const handleSavePermission = useCallback(async () => {
    await updateWorkspacePermission({
      id: workspace?.id ?? '',
      permission: {
        workspaceId: workspace?.id ?? '',
        allowMemberInvite: inviteAllow === 'allow',
        allowOwnerTransfer: transferAllow === 'allow',
      },
    })
    onSuccess()
  }, [inviteAllow, transferAllow, workspace?.id, updateWorkspacePermission, onSuccess])
  return <>
    <Label>{t('permissions.invite.label', { ns: 'workspace' })}</Label>
    <RadioGroup className='mb-2' value={inviteAllow} onValueChange={setInviteAllow}>
      <div className='flex items-start gap-x-2'>
        <RadioGroupItem value='allow' id='invite-allow' />
        <Label htmlFor='invite-allow'>
          <div className='flex flex-col gap-y-1'>
            <span>{t('allow', { ns: 'common' })}</span>
            <span className='text-sm font-normal text-muted-foreground'>{t('permissions.invite.allow.description', { ns: 'workspace' })}</span>
          </div>
        </Label>
      </div>
      <div className='flex items-start gap-x-2'>
        <RadioGroupItem value='deny' id='invite-deny' />
        <Label htmlFor='invite-deny'>
          <div className='flex flex-col gap-y-1'>
            <span>{t('deny', { ns: 'common' })}</span>
            <span className='text-sm font-normal text-muted-foreground'>{t('permissions.invite.deny.description', { ns: 'workspace' })}</span>
          </div>
        </Label>
      </div>
    </RadioGroup>
    <Label>{t('permissions.transfer.label', { ns: 'workspace' })}</Label>
    <RadioGroup value={transferAllow} onValueChange={setTransferAllow}>
      <div className='flex items-start gap-x-2'>
        <RadioGroupItem value='allow' id='transfer-allow' />
        <Label htmlFor='transfer-allow'>
          <div className='flex flex-col gap-y-1'>
            <span>{t('allow', { ns: 'common' })}</span>
          </div>
        </Label>
      </div>
      <div className='flex items-start gap-x-2'>
        <RadioGroupItem value='deny' id='transfer-deny' />
        <Label htmlFor='transfer-deny'>
          <div className='flex flex-col gap-y-1'>
            <span>{t('deny', { ns: 'common' })}</span>
          </div>
        </Label>
      </div>
    </RadioGroup>
    <DialogFooter>
      <DialogClose asChild>
        <Button variant='secondary'>{t('cancel', { ns: 'common' })}</Button>
      </DialogClose>
      <Button variant='default' disabled={isUpdatingPermission} loading={isUpdatingPermission} onClick={handleSavePermission}>{t('save', { ns: 'common' })}</Button>
    </DialogFooter>
  </>
}

export default WorkspacePermissionSettingDialog
