'use client'

import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useCredentialStore } from '../credential-store'
import { Button } from '@/components/ui/button'
import { useTranslation } from 'react-i18next'
import { TriangleAlert } from 'lucide-react'

const ErrorDialog = () => {
  const showErrorDialog = useCredentialStore(state => state.showErrorDialog)
  const setShowErrorDialog = useCredentialStore(state => state.setShowErrorDialog)
  const errorMessage = useCredentialStore(state => state.errorMessage)
  const { t } = useTranslation()

  return <Dialog open={showErrorDialog}
    onOpenChange={(v) => {
      setShowErrorDialog?.(v, '')
    }}>
    <DialogContent>
      <DialogHeader>
        <DialogTitle className='flex items-center'><TriangleAlert className='mr-2 inline-block h-4 w-4 text-red-500' />{t('errorDialog.errorTitle', { ns: 'credentials' })}</DialogTitle>
        <DialogDescription>{t('errorDialog.errorDescription', { ns: 'credentials' })}</DialogDescription>
      </DialogHeader>
      <div className='max-h-96 w-full overflow-y-auto wrap-break-word'>
        <span>{errorMessage ?? 'error message invalid'}</span>
      </div>
      <DialogFooter>
        <DialogClose asChild>
          <Button>{t('confirm', { ns: 'common' })}</Button>
        </DialogClose>
      </DialogFooter>
    </DialogContent>
  </Dialog >
}

export default ErrorDialog
