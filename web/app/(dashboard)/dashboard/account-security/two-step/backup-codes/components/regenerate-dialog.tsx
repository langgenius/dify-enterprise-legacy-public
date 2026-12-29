'use client'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useMFAGetNewBackupCodes } from '@/services/mfa'
import { DialogTrigger } from '@radix-ui/react-dialog'
import { RefreshCwIcon } from 'lucide-react'
import { useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

export default function RegenerateDialog() {
  const { t } = useTranslation()
  const { isPending, mutateAsync: getNewBackupCodes } = useMFAGetNewBackupCodes()
  const [open, setOpen] = useState(false)
  const handleConfirm = useCallback(() => {
    getNewBackupCodes().then(() => {
      toast.success(t('backupCodePage.regenerateSuccess', { ns: 'accountSecurity' }))
      setOpen(false)
    })
  }, [getNewBackupCodes, t])
  return <Dialog open={open} onOpenChange={setOpen}>
    <DialogTrigger asChild>
      <Button variant='ghost'>
        <RefreshCwIcon />
        <span>{t('backupCodePage.regenerate', { ns: 'accountSecurity' })}</span>
      </Button>
    </DialogTrigger>
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{t('backupCodePage.regenerateDialog.title', { ns: 'accountSecurity' })}</DialogTitle>
        <DialogDescription></DialogDescription>
      </DialogHeader>
      <p className='system-sm text-muted-foreground'>{t('backupCodePage.regenerateDialog.description', { ns: 'accountSecurity' })}</p>
      <DialogFooter>
        <DialogClose asChild>
          <Button variant='secondary'>{t('cancel', { ns: 'common' })}</Button>
        </DialogClose>
        <Button disabled={isPending} onClick={handleConfirm}>
          {t('backupCodePage.regenerateDialog.confirm', { ns: 'accountSecurity' })}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
}
