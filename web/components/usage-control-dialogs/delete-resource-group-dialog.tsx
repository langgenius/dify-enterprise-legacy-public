'use client'

import { useTranslation } from 'react-i18next'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { useDeleteResourceGroup } from '@/services/usage-control'
import { toast } from 'sonner'
import { useRouter } from 'next/navigation'

type Props = {
  open: boolean
  onOpenChange: (open: boolean) => void
  groupName: string
  resourceGroupId: string
}

export function DeleteResourceGroupDialog({ open, onOpenChange, groupName, resourceGroupId }: Props) {
  const { t } = useTranslation()
  const router = useRouter()
  const deleteResourceGroup = useDeleteResourceGroup()

  const handleConfirm = async () => {
    try {
      await deleteResourceGroup.mutateAsync(resourceGroupId)
      toast.success(t('deleteSuccess', { ns: 'common' }))
      onOpenChange(false)
      router.push('/dashboard/usage-control')
    }
    catch (error) {
      console.error('删除资源组失败:', error)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-[480px]">
        <DialogHeader>
          <DialogTitle>{t('deleteGroupTitle', { ns: 'usageControl' })}</DialogTitle>
          <DialogDescription>
            {t('deleteGroupDescription', {
              ns: 'usageControl',
              groupName,
            })}
          </DialogDescription>
        </DialogHeader>
        <DialogFooter className="gap-2">
          <Button variant="secondary" onClick={() => onOpenChange(false)} disabled={deleteResourceGroup.isPending}>
            {t('cancel', { ns: 'common' })}
          </Button>
          <Button onClick={handleConfirm} className="bg-blue-600 hover:bg-blue-700" disabled={deleteResourceGroup.isPending}>
            {deleteResourceGroup.isPending ? t('deleting', { ns: 'common' }) : t('confirm', { ns: 'common' })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
