'use client'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { useGlobalStore } from '@/context/global-context'
import { useLoginTypes } from '@/services/authentication'
import { useUpdateSCIMSettings } from '@/services/scim'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

export default function EnableOrDisableSCIMDialog() {
  const { t } = useTranslation()
  const { data: authMethods } = useLoginTypes()
  const scimSettings = useGlobalStore(s => s.scimSettings)
  const enabled = scimSettings?.enabled
  const { isPending, mutateAsync: updateSCIMSettings } = useUpdateSCIMSettings()
  const [open, setOpen] = useState(false)
  const [openTips, setOpenTips] = useState(false)
  const handleConfirm = async () => {
    await updateSCIMSettings({
      enabled: !enabled,
      lastSyncTime: undefined,
    })
    toast.success(enabled ? t('scim.disable.success', { ns: 'authentication' }) : t('scim.enable.success', { ns: 'authentication' }))
    setOpen(false)
    if (!enabled && authMethods?.isAllowRegister)
      setOpenTips(true)
  }
  return (<>
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        {enabled
          ? <Button size='sm' variant='destructive'>{t('scim.disable.button', { ns: 'authentication' })}</Button>
          : <Button size='sm'>{t('enable', { ns: 'common' })}</Button>}
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{enabled ? t('scim.disable.title', { ns: 'authentication' }) : t('scim.enable.title', { ns: 'authentication' })}</DialogTitle>
          <DialogDescription>{enabled ? t('scim.disable.description', { ns: 'authentication' }) : t('scim.enable.description', { ns: 'authentication' })}</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <DialogClose asChild>
            <Button type='button' variant='outline'>{t('cancel', { ns: 'common' })}</Button>
          </DialogClose>
          <Button disabled={isPending} type='button' onClick={handleConfirm}>{t('confirm', { ns: 'common' })}</Button>
        </DialogFooter>
      </DialogContent >
    </Dialog>
    {openTips && <Dialog open={openTips} onOpenChange={setOpenTips}>
      <DialogContent className='min-w-[640px]'>
        <DialogHeader>
          <DialogTitle>{t('scim.disable.notAllowRegisterTitle', { ns: 'authentication' })}</DialogTitle>
        </DialogHeader>
        <DialogDescription />
        <p>{t('scim.disable.notAllowRegisterTips1', { ns: 'authentication' })}</p>
        <p>{t('scim.disable.notAllowRegisterTips2', { ns: 'authentication' })}</p>
        <p>{t('scim.disable.notAllowRegisterTips3', { ns: 'authentication' })}</p>
        <DialogFooter>
          <DialogClose asChild>
            <Button type='button'>{t('confirm', { ns: 'common' })}</Button>
          </DialogClose>
        </DialogFooter>
      </DialogContent>
    </Dialog>}
  </>
  )
}
