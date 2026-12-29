'use client'

import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'

type DeleteAccessPolicyDialogProps = {
  open: boolean
  policyName: string
  onOpenChange: (open: boolean) => void
  onConfirm: () => void
  isPending?: boolean
}

export function DeleteAccessPolicyDialog({ open, policyName, onOpenChange, onConfirm, isPending }: DeleteAccessPolicyDialogProps) {
  const { t } = useTranslation()

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-[480px]">
        <DialogHeader>
          <DialogTitle className="pr-6 leading-6 break-all">
            {t('accessPolicy.deleteDialog.title', {
              ns: 'rbac',
              name: policyName,
            })}
          </DialogTitle>
          <DialogDescription>
            {t('accessPolicy.deleteDialog.description', { ns: 'rbac' })}
          </DialogDescription>
        </DialogHeader>
        <DialogFooter className="gap-2">
          <Button variant="secondary" onClick={() => onOpenChange(false)} disabled={isPending}>
            {t('cancel', { ns: 'common' })}
          </Button>
          <Button variant="destructive" onClick={onConfirm} disabled={isPending}>
            {isPending ? t('deleting', { ns: 'common' }) : t('confirm', { ns: 'common' })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
