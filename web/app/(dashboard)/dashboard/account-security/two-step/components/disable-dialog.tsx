'use client'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { useGlobalStore } from '@/context/global-context'
import { useUpdateMFAStatusUser } from '@/services/mfa'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

export default function DisabledUserMFADialog() {
  const { t } = useTranslation()
  const mfaInfo = useGlobalStore(s => s.mfa)
  const { isPending, mutateAsync: updateMFAStatusUser } = useUpdateMFAStatusUser()
  const handleDisable = () => {
    updateMFAStatusUser({ enabled: false }).then(() => {
      toast.success(t('twoStep.disable.success', { ns: 'accountSecurity' }))
    })
  }
  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button disabled={mfaInfo.globalEnabled} variant='secondary'>
          {t('twoStep.disableBtn', { ns: 'accountSecurity' })}
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('twoStep.disable.title', { ns: 'accountSecurity' })}</DialogTitle>
          <DialogDescription>{t('twoStep.disable.description', { ns: 'accountSecurity' })}</DialogDescription>
        </DialogHeader>
        <div className='flex justify-end space-x-2'>
          <DialogClose asChild>
            <Button variant='secondary'>
              {t('cancel', { ns: 'common' })}
            </Button>
          </DialogClose>
          <Button variant='destructive' onClick={handleDisable} disabled={isPending}>
            {t('confirm', { ns: 'common' })}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
