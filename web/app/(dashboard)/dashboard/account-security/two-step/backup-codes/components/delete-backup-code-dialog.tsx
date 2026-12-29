'use client'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useMFADeleteBackupCodes } from '@/services/mfa'
import { DialogTrigger } from '@radix-ui/react-dialog'
import { TrashIcon } from 'lucide-react'
import { useRouter } from 'next/navigation'
import { useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

export default function DeleteBackupCodeDialog() {
  const { t } = useTranslation()
  const router = useRouter()
  const { isPending, mutateAsync: deleteBackupCode } = useMFADeleteBackupCodes()
  const [open, setOpen] = useState(false)
  const handleConfirm = useCallback(() => {
    deleteBackupCode().then(() => {
      toast.success(t('backupCodePage.deleteSuccess', { ns: 'accountSecurity' }))
      setOpen(false)
      router.back()
    })
  }, [deleteBackupCode, t, router])
  return <Dialog open={open} onOpenChange={setOpen}>
    <DialogTrigger asChild>
      <Button variant='ghost' className='text-red-500'>
        <TrashIcon />
        <span>{t('delete', { ns: 'common' })}</span>
      </Button>
    </DialogTrigger>
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{t('backupCodePage.deleteDialog.title', { ns: 'accountSecurity' })}</DialogTitle>
        <DialogDescription></DialogDescription>
      </DialogHeader>
      <p className='system-sm text-muted-foreground'>{t('backupCodePage.deleteDialog.description', { ns: 'accountSecurity' })}</p>
      <DialogFooter>
        <DialogClose>
          <Button variant='secondary'>{t('cancel', { ns: 'common' })}</Button>
        </DialogClose>
        <Button disabled={isPending} onClick={handleConfirm}>
          {t('confirm', { ns: 'common' })}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
}
