'use client'
import CopyToClipboard from '@/components/copy-to-clipboard'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useCreateSCIM } from '@/services/scim'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

type Props = {
  open: boolean
  hadGenerated: boolean
  onOpenChange: (open: boolean) => void
}

export default function AddSCIMDialog(props: Props) {
  const { t } = useTranslation()
  const { isPending, mutateAsync: createToken } = useCreateSCIM()
  const [token, setToken] = useState('')
  const handleConfirm = async () => {
    const ret = await createToken()
    if (ret.token)
      setToken(ret.token)
  }
  return (
    <Dialog open={props.open} onOpenChange={(v) => {
      setToken('')
      props.onOpenChange(v)
    }}>
      <DialogContent>
        {props.hadGenerated ? <DialogHeader>
          <DialogTitle>{t('scim.reGenerate.title', { ns: 'authentication' })}</DialogTitle>
          <DialogDescription>{t('scim.reGenerate.description', { ns: 'authentication' })}</DialogDescription>
        </DialogHeader> : <DialogHeader>
          <DialogTitle>{t('scim.generate.title', { ns: 'authentication' })}</DialogTitle>
          <DialogDescription>{t('scim.generate.description', { ns: 'authentication' })}</DialogDescription>
        </DialogHeader>}
        {(token && token.length > 0) ? (
          <>
            <p className='system-sm text-muted-foreground'>{t('scim.storeTokenTip', { ns: 'authentication' })}</p>
            <div className='flex h-8 gap-2'>
              <p className='w-full truncate'>{token}</p>
              <CopyToClipboard value={token} />
            </div>
            <DialogFooter>
              <DialogClose asChild>
                <Button type='button' variant='outline'>{t('close', { ns: 'common' })}</Button>
              </DialogClose>
            </DialogFooter>
          </>)
          : <DialogFooter>
            <DialogClose asChild>
              <Button type='button' variant='outline'>{t('cancel', { ns: 'common' })}</Button>
            </DialogClose>
            <Button disabled={isPending} type='button' variant='default' onClick={handleConfirm}>{t('generate', { ns: 'common' })}</Button>
          </DialogFooter >
        }
      </DialogContent >
    </Dialog >
  )
}
