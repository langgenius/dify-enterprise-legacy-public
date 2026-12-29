'use client'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useMFADelete } from '@/services/mfa'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

type DeleteUserMFADialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
}

export default function DeleteUserMFADialog(props: DeleteUserMFADialogProps) {
  const { open, onOpenChange } = props
  const { t } = useTranslation()
  const { isPending, mutateAsync: deleteUserMFA } = useMFADelete()
  const handleDelete = () => {
    deleteUserMFA().then(() => {
      toast.success(t('twoStep.delete.success', { ns: 'accountSecurity' }))
    })
  }
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('twoStep.delete.title', { ns: 'accountSecurity' })}</DialogTitle>
          <DialogDescription>{t('twoStep.delete.description', { ns: 'accountSecurity' })}</DialogDescription>
        </DialogHeader>
        <div className='flex justify-end space-x-2'>
          <DialogClose asChild>
            <Button variant='secondary'>
              {t('cancel', { ns: 'common' })}
            </Button>
          </DialogClose>
          <Button variant='destructive' onClick={handleDelete} disabled={isPending}>
            {t('confirm', { ns: 'common' })}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
